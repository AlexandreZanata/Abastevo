//go:build integration && fiscalrestore

package adapters_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BUC-FIS-RECOVERY-02. Exercise the administrative script on the disposable
// source only. The separate NF-e drill covers a physically distinct restore.
func TestFiscalDPSRecoveryAdmission(t *testing.T) {
	container := os.Getenv("NFE_SOURCE_CONTAINER")
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(container) || dsn == "" {
		t.Fatal("explicit disposable source container and local admin URL required")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "postgres" ||
		cfg.ConnConfig.Port == 0 || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("isolated IPv4 PostGIS source required")
	}
	x := expenseSplitFixture(t)
	admin := x.f.Admin
	source := admin.Config().ConnConfig
	if source.Host != "127.0.0.1" || source.Port != cfg.ConnConfig.Port || source.User != "postgres" ||
		len(source.Fallbacks) != 0 || !regexp.MustCompile(`^emp_isolation_[0-9a-f]{16}$`).MatchString(source.Database) {
		t.Fatal("isolated orgtest database required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w, p, _ := syntheticDPSWorker(t, x)
	a, in := dpsApproval(t, x, previewInput(t, x), w.LeafDER)
	org, op := p.Scope.OrgID().String(), a.OperationID
	if replay, err := w.Reserve(ctx, p, a, in); err != nil || replay {
		t.Fatal("reserve synthetic declaration")
	}
	dpsProgress(t, w, p, op, dispatch.Signed)
	interrupted, stop := context.WithCancel(ctx)
	defer stop()
	sends := 0
	w.Transport = syntheticExchange(func(_ context.Context, signed []byte, lookup bool) (dispatch.State, []byte) {
		if lookup || len(signed) == 0 {
			t.Fatal("expected a synthetic submission")
		}
		sends++
		stop()
		return dispatch.Uncertain, nil
	})
	if _, err := w.Advance(interrupted, p, op); err == nil || sends != 1 {
		t.Fatal("expected a single interrupted submission")
	}
	if got := dpsProgress(t, w, p, op, dispatch.Sending); got.Revision != 4 || got.Checks != 0 {
		t.Fatal("unexpected original attempt")
	}
	ageDPS(t, x, op)

	// No serving role, memberships or table-level INSERT. The shared script
	// helpers independently match the local cluster ID before invoking psql.
	var entropy [32]byte
	rand.Read(entropy[:])
	login, password := "dps_observer_"+hex.EncodeToString(entropy[:8]), hex.EncodeToString(entropy[8:])
	role := pgx.Identifier{login}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE ROLE "+role+
		" LOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '"+password+"'"); err != nil {
		t.Fatal("create isolated DPS observer")
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		if _, err := admin.Exec(cleanup, "DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Error("remove isolated DPS observer")
		}
	})
	if _, err := admin.Exec(ctx, `GRANT SELECT ON public.org_fiscal_dps_series,public.org_fiscal_dps_jobs,
		public.org_fiscal_dps_steps,public.fiscal_journal_permits TO `+role+`;
		GRANT INSERT(org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,
		prior_checks,evidence_box) ON public.org_fiscal_dps_steps TO `+role); err != nil {
		t.Fatal("grant observer columns")
	}
	pool := x.f.ScriptRuntimePool(t, login, password, 2)
	attemptDenied := func() {
		t.Helper()
		fiscalRecoveryAttempt(t, ctx, admin, container, login, "DPS", org, op, p.Member, false)
		var hidden bool
		err := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM public.fiscal_journal_permits)
				AND NOT EXISTS (SELECT FROM public.org_fiscal_dps_jobs)
				AND NOT EXISTS (SELECT FROM public.org_fiscal_dps_steps)
				AND NOT EXISTS (SELECT FROM public.org_fiscal_dps_series)`).Scan(&hidden)
		})
		if err != nil || !hidden {
			t.Fatal("failed admission exposed private history")
		}
	}
	attemptDenied() // The source primary still has an active permit.
	journalRevoke(t, admin, w.Store.Pool.Config().ConnConfig.User, "DPS")
	for _, extra := range []string{"INSERT ON public.org_fiscal_dps_jobs", "INSERT(recorded_at) ON public.org_fiscal_dps_steps"} {
		if _, err := admin.Exec(ctx, "GRANT "+extra+" TO "+role); err != nil {
			t.Fatal("simulate an excessive observer grant")
		}
		attemptDenied()
		if _, err := admin.Exec(ctx, "REVOKE "+extra+" FROM "+role); err != nil {
			t.Fatal("remove excessive observer grant")
		}
	}
	// RLS can still report active when a mandatory policy no longer
	// applies to the observer. Simulate a role-only policy on this test DB.
	if _, err := admin.Exec(ctx, "ALTER POLICY org_fiscal_dps_steps_permit_append ON public.org_fiscal_dps_steps TO postgres"); err != nil {
		t.Fatal("simulate policy scope drift")
	}
	attemptDenied()
	if _, err := admin.Exec(ctx, "ALTER POLICY org_fiscal_dps_steps_permit_append ON public.org_fiscal_dps_steps TO PUBLIC"); err != nil {
		t.Fatal("restore policy scope")
	}
	fiscalRecoveryAdmission(t, ctx, admin, admin, container, login, "DPS", org, op, p.Member, "")

	// A direct login can see exactly the approved history. The only
	// admissible next action is a lookup. Roll its SQL probe back.
	probe := errors.New("discard synthetic lookup")
	var scoped bool
	err = database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT current_user=session_user AND current_user=$1::name
			AND NOT EXISTS (SELECT FROM pg_catalog.pg_auth_members WHERE member=current_user::regrole)
			AND NOT has_column_privilege('public.org_fiscal_dps_steps','recorded_at','INSERT')
			AND NOT has_any_column_privilege('public.org_fiscal_dps_jobs','INSERT,UPDATE')
			AND (SELECT count(*) FROM public.fiscal_journal_permits WHERE family='DPS' AND access_mode='RECOVERY'
				AND org_id=$2 AND operation_id=$3 AND member_id=$4)=1
			AND (SELECT count(*) FROM public.org_fiscal_dps_jobs WHERE org_id=$2 AND operation_id=$3)=1
			AND (SELECT count(*) FROM public.org_fiscal_dps_steps WHERE org_id=$2 AND operation_id=$3)=4`,
			login, org, op, p.Member).Scan(&scoped)
		if err != nil || !scoped {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO public.org_fiscal_dps_steps(org_id,operation_id,revision,
			actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks)
			VALUES ($1,$2,5,$3,'CHECKING',1,4,'SENDING',0)`, org, op, p.Member)
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		return probe
	})
	if !scoped || !errors.Is(err, probe) {
		t.Fatal("the approved observer could not claim the original lookup")
	}
	for _, sql := range []string{
		`INSERT INTO public.org_fiscal_dps_steps(org_id,operation_id,revision,
			actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks)
			VALUES ($1,$2,4,$3,'SENDING',0,3,'SIGNED',0)`,
		`INSERT INTO public.org_fiscal_dps_steps(org_id,operation_id,revision,
			actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks,evidence_box)
			VALUES ($1,$2,5,$3,'MATCHED',0,4,'SENDING',0,decode(repeat('00',64),'hex'))`,
	} {
		err := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, org, op, p.Member)
			return err
		})
		if linkSQLState(err) != "42501" {
			t.Fatal("observer could submit or accept a result without a lookup")
		}
	}
	var unchanged bool
	err = admin.QueryRow(ctx, `SELECT count(*)=4 AND count(*) FILTER (WHERE stage='SENDING' AND revision=4 AND checks=0)=1
		FROM public.org_fiscal_dps_steps WHERE org_id=$1 AND operation_id=$2`, org, op).Scan(&unchanged)
	if err != nil || !unchanged || sends != 1 {
		t.Fatal("admission changed original history")
	}
}
