//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// B-BR-FIS-042. A stale snapshot and copied operator grants must never
// authorize another issue. Keep the original approval and signer usable.
func TestFiscalDPSJournalFence(t *testing.T) {
	ctx := t.Context()
	x := expenseSplitFixture(t)
	primary, p, _ := syntheticDPSWorker(t, x)
	recovery := primary
	recovery.Store.Pool = dpsOperatorPool(t, x)
	pool, admin := recovery.Store.Pool, x.f.Admin
	catalog, err := audit.NewCatalog(fiscal.DPSDefinitions())
	if err != nil {
		t.Fatal("DPS audit catalog")
	}
	recovery.Store.Audit = auditpg.NewStore(pool, catalog)
	login := pool.Config().ConnConfig.User
	issuer := primary.Store.Pool.Config().ConnConfig.User
	if login == issuer {
		t.Fatal("expected independent operator logins")
	}
	m := previewInput(t, x)
	a, in := dpsApproval(t, x, m, primary.LeafDER)
	org, op := p.Scope.OrgID().String(), a.OperationID
	// Both primaries contend for the same operation. Only one may allocate.
	start, results := make(chan struct{}), make(chan bool, 2)
	for _, worker := range []fiscal.DPSWorker{primary, recovery} {
		go func() {
			<-start
			replay, err := worker.Reserve(ctx, p, a, in)
			if err != nil {
				t.Error("concurrent primary reservation failed", err)
			}
			results <- replay
		}()
	}
	close(start)
	if first, second := <-results, <-results; first == second {
		t.Fatal("expected exactly one primary reservation")
	}

	// Prepare a second valid command so a scope mismatch cannot be
	// mistaken for a missing job or an invalid number.
	sale, draft := onboardingID(t), onboardingID(t)
	x.call(t, x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": sale, "kind": "SERVICE", "amount_centavos": 12345}, 200, "", "")
	x.call(t, x.owner, "/fiscal/drafts/create", map[string]any{"schema_version": 1, "operation_id": draft, "sale_id": sale, "model": "NFSE"}, 200, "", "")
	m["sale_id"], m["draft_id"], m["number"] = sale, draft, 52
	next, nextIn := dpsApproval(t, x, m, primary.LeafDER)
	checkRows := func(jobs, steps int) {
		t.Helper()
		var ok bool
		err := admin.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM org_fiscal_dps_series WHERE org_id=$1)=1 AND
			(SELECT count(*) FROM org_fiscal_dps_jobs WHERE org_id=$1)=$2 AND
			(SELECT count(*) FROM org_fiscal_dps_steps WHERE org_id=$1)=$3 AND
			(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.dps.reserved')=$2 AND
			(SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1)=2`, org, jobs, steps).Scan(&ok)
		if err != nil || !ok {
			t.Fatal("unexpected allocation, journal history or ledger effects")
		}
	}
	journalRevoke(t, admin, login, "DPS")
	journalPermit(t, admin, login, "DPS", org, next.OperationID, p.Member)
	if _, err := recovery.Reserve(ctx, p, next, nextIn); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery allocated a new number", err)
	}
	checkRows(1, 1)
	if replay, err := primary.Reserve(ctx, p, next, nextIn); replay || err != nil {
		t.Fatal("second primary reservation failed", err)
	}
	checkRows(2, 2)

	var signs, posts, lookups int
	var original []byte
	recovery.ApproveSignature = func(context.Context, []byte, []byte) error {
		signs++
		return nil
	}
	recovery.Transport = syntheticExchange(func(_ context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		if !lookup {
			posts++
			t.Error("recovery attempted a submission")
		} else {
			lookups++
		}
		if len(original) == 0 || !bytes.Equal(raw, original) {
			t.Error("recovery did not reconcile the original signed bytes")
		}
		return dispatch.Matched, matchingInvoice(raw)
	})
	hidden := func(reason string, sharedSeries bool) {
		t.Helper()
		var invisible bool
		err := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM org_fiscal_dps_jobs WHERE operation_id=$1)
				AND NOT EXISTS (SELECT FROM org_fiscal_dps_steps WHERE operation_id=$1)
				AND (EXISTS (SELECT FROM org_fiscal_dps_series))=$2::boolean`, op, sharedSeries).Scan(&invisible)
		})
		if err != nil || !invisible {
			t.Fatal(reason, "exposed private history")
		}
		if _, err := recovery.Advance(ctx, p, op); !errors.Is(err, app.ErrMissing) {
			t.Fatal(reason, "exposed the operation", err)
		}
	}
	hidden("another operation", true)
	journalRevoke(t, admin, login, "DPS")
	hidden("missing permit", false)
	journalPermit(t, admin, login, "NFE", "", "", "")
	hidden("wrong journal", false)
	journalRevoke(t, admin, login, "NFE")
	other := secondCheckoutCompany(t, x)
	journalPermit(t, admin, login, "DPS", other.scope.OrgID().String(), op, other.owner.member)
	hidden("another organization", false)
	for _, tc := range []struct{ reason, sql string }{
		{"expired permit", `UPDATE public.fiscal_journal_permits SET expires_at=clock_timestamp()-interval '2 seconds'
			WHERE login_name=$1 AND family='DPS'`},
		{"recreated login", `UPDATE public.fiscal_journal_permits SET login_oid=0::oid WHERE login_name=$1 AND family='DPS'`},
		{"copied database", `UPDATE public.fiscal_journal_permits SET database_oid=0::oid WHERE login_name=$1 AND family='DPS'`},
	} {
		journalPermit(t, admin, login, "DPS", org, op, p.Member)
		tag, err := admin.Exec(ctx, tc.sql, login)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal("simulate", tc.reason)
		}
		hidden(tc.reason, false)
	}
	// A switched role has the primary grants and a valid permit for that
	// name, but the session did not authenticate as that operator.
	var switched bool
	err = pgx.BeginFunc(ctx, admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{issuer}.Sanitize()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT session_user<>current_user AND current_user=$1::name
			AND NOT EXISTS (SELECT FROM public.fiscal_journal_permits)
			AND NOT EXISTS (SELECT FROM public.org_fiscal_dps_jobs)`, issuer).Scan(&switched)
	})
	if err != nil || !switched {
		t.Fatal("role switching exposed the primary permit")
	}
	journalPermit(t, admin, login, "DPS", org, op, p.Member)
	if _, err := recovery.Advance(ctx, p, next.OperationID); !errors.Is(err, app.ErrMissing) {
		t.Fatal("recovery could access a second operation", err)
	}
	if _, err := recovery.Reserve(ctx, p, a, in); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery could replay a primary command", err)
	}
	deniedSQL := func(reason, sql string, args ...any) {
		t.Helper()
		err := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
		if linkSQLState(err) != "42501" {
			t.Fatalf("%s must fail with insufficient privilege, got %q", reason, linkSQLState(err))
		}
	}
	deniedSQL("grant", `INSERT INTO public.fiscal_journal_permits DEFAULT VALUES`)
	deniedSQL("extend", `UPDATE public.fiscal_journal_permits SET expires_at=clock_timestamp()+interval '1 day'
		WHERE login_name=current_user AND family='DPS'`)
	deniedSQL("revoke", `DELETE FROM public.fiscal_journal_permits WHERE login_name=current_user AND family='DPS'`)
	const appendStep = `INSERT INTO org_fiscal_dps_steps(org_id,operation_id,revision,actor_membership_id,
		stage,checks,prior_revision,prior_stage,prior_checks,evidence_box)
		SELECT org_id,operation_id,revision+1,$2::uuid,$3::text,checks+CASE WHEN $3::text='CHECKING' THEN 1 ELSE 0 END,
		revision,stage,checks,$5::bytea FROM org_fiscal_dps_steps WHERE operation_id=$1 AND stage=$4::text`
	if _, err := recovery.Advance(ctx, p, op); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery signed a reserved snapshot", err)
	}
	deniedSQL("sign", appendStep, op, p.Member, "SIGNING", "RESERVED", nil)
	checkRows(2, 2)
	dpsProgress(t, primary, p, op, dispatch.Signed)
	if _, err := recovery.Advance(ctx, p, op); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("recovery submitted a signed snapshot", err)
	}
	// The negative test intentionally retains the primary's table grant.
	// A 42501 here must come from the policy, not a missing INSERT grant.
	var broad bool
	if err := pool.QueryRow(ctx, `SELECT has_table_privilege('public.org_fiscal_dps_steps','INSERT')
		AND row_security_active('public.org_fiscal_dps_steps')`).Scan(&broad); err != nil || !broad {
		t.Fatal("test requires copied operator grants and active RLS")
	}
	deniedSQL("submit", appendStep, op, p.Member, "SENDING", "SIGNED", nil)
	checkRows(2, 4)
	if signs != 0 || posts != 0 || lookups != 0 {
		t.Fatal("pre-send history invoked a protected callback")
	}

	// Lose the primary response after committing SENDING. Disable primary
	// authority before granting any external work to the recovery worker.
	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()
	primary.Transport = syntheticExchange(func(_ context.Context, raw []byte, lookup bool) (dispatch.State, []byte) {
		if lookup || len(original) != 0 {
			t.Error("unexpected primary exchange")
		}
		posts++
		original = bytes.Clone(raw)
		cancel()
		return dispatch.Matched, matchingInvoice(raw)
	})
	if _, err := primary.Advance(interrupted, p, op); err == nil || len(original) == 0 {
		t.Fatal("primary response was not lost after submission")
	}
	journalRevoke(t, admin, issuer, "DPS")
	// Install the actual recovery column grant. The database supplies the
	// event time, including when the caller tries to backdate a valid lookup.
	role := pgx.Identifier{login}.Sanitize()
	if _, err := admin.Exec(ctx, `REVOKE INSERT ON public.org_fiscal_dps_series,public.org_fiscal_dps_jobs,
		public.org_fiscal_dps_steps FROM `+role+`; GRANT INSERT(org_id,operation_id,revision,actor_membership_id,
		stage,checks,prior_revision,prior_stage,prior_checks,evidence_box) ON public.org_fiscal_dps_steps TO `+role); err != nil {
		t.Fatal("restrict recovery to database-timed observations")
	}
	dpsProgress(t, recovery, p, op, dispatch.Sending)
	ageDPS(t, x, op)
	deniedSQL("timestamp override", `INSERT INTO org_fiscal_dps_steps(org_id,operation_id,revision,actor_membership_id,
		stage,checks,prior_revision,prior_stage,prior_checks,recorded_at)
		SELECT org_id,operation_id,revision+1,actor_membership_id,'CHECKING',checks+1,revision,stage,checks,
		clock_timestamp()-interval '5 minutes' FROM org_fiscal_dps_steps WHERE operation_id=$1 AND stage='SENDING'`, op)
	deniedSQL("wrong actor", appendStep, op, x.finance.member, "CHECKING", "SENDING", nil)
	deniedSQL("direct uncertainty", appendStep, op, p.Member, "UNCERTAIN", "SENDING", nil)
	for _, stage := range []string{"MATCHED", "REJECTED"} {
		deniedSQL("direct "+stage, appendStep, op, p.Member, stage, "SENDING", make([]byte, 64))
	}
	checkRows(2, 5)
	got := dpsProgress(t, recovery, p, op, dispatch.Matched)
	if again := dpsProgress(t, recovery, p, op, dispatch.Matched); got != again ||
		got.Checks != 1 || got.Revision != 6 || signs != 0 || posts != 1 || lookups != 1 {
		t.Fatal("recovery did not stop after exactly one original inquiry")
	}
	checkRows(2, 7)
	journalRevoke(t, admin, login, "DPS")
	hidden("revoked access to completed evidence", false)
}
