//go:build integration && fiscalrestore

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// B-BR-FIS-222 and BUC-FIS-216. A copy taken after one submission of a
// cancellation resolves it by lookup on another server. A second one, still
// unsent on the copy and sent on the source, never moves there.
func TestFiscalEventJournalRestore(t *testing.T) {
	c := newEventCase(t)
	ctx, admin, dsn, container, clone := fiscalRestoreLab(t, c.x)
	org := c.p.Scope.OrgID().String()
	interrupted := func(id string) {
		t.Helper()
		call, stop := context.WithCancel(ctx)
		defer stop()
		w := c.w
		w.Submit = func(work context.Context, body []byte) ([]byte, error) {
			_, _ = c.authority.submit(work, body)
			stop()
			return nil, context.Canceled
		}
		if _, err := w.Advance(call, c.p, id); err == nil {
			t.Fatal("missing interrupted intent")
		}
		c.progress(t, c.w, id, dispatch.Sending)
	}
	id := c.reserve(t, c.document(t, "55"), eventEnd(event.Cancel), "")
	c.progress(t, c.w, id, dispatch.Signed)
	stale := c.reserve(t, c.document(t, "55"), eventEnd(event.Cancel), "")
	c.progress(t, c.w, stale, dispatch.Signed)
	interrupted(id)
	ageEvent(t, c.x, id)
	clone()
	interrupted(stale)
	for _, w := range []fiscal.EventWorker{c.w, c.other} {
		journalRevoke(t, c.x.f.Admin, w.Store.Pool.Config().ConnConfig.User, "EVENT")
	}

	restored := eventRestoreOperator(t, ctx, admin, dsn)
	login := restored.Config().ConnConfig.User
	w := fiscal.EventWorker{Store: eventStore(t, c.x, restored), Vault: c.w.Vault, Gate: nfe.SyntheticEventGate(), Policy: eventTestPolicy{c.authority},
		Authorize: eventPermit, Lookup: c.authority.lookup}
	if _, err := w.Advance(ctx, c.p, id); !errors.Is(err, app.ErrMissing) {
		t.Fatal("the copy opened the event journal by itself", err)
	}
	// A login that can also read the return links is refused.
	run := fiscalRecoveryScript(t, ctx, admin, container, login, "EVENT")
	review := fiscalSourceReview(t, ctx, c.x.f.Admin, admin, login, "EVENT", org, id, c.p.Member)
	role := pgx.Identifier{login}.Sanitize()
	for _, extra := range []string{"SELECT ON public.org_fiscal_event_returns", "INSERT ON public.org_fiscal_event_jobs", "SELECT ON public.org_fiscal_nfe_steps"} {
		if _, err := admin.Exec(ctx, "GRANT "+extra+" TO "+role); err != nil {
			t.Fatal(err)
		}
		run(review, 3)
		fiscalPermitVersion(t, ctx, admin, review, false)
		if _, err := admin.Exec(ctx, "REVOKE "+extra+" FROM "+role); err != nil {
			t.Fatal(err)
		}
	}
	fiscalRecoveryAdmission(t, ctx, c.x.f.Admin, admin, container, login, "EVENT", org, id, c.p.Member, stale)
	got := c.progress(t, w, id, dispatch.Matched)
	if again := c.progress(t, w, id, dispatch.Matched); got.Checks != 1 || got.Revision != 6 || again != got {
		t.Fatal("recovery was not exactly one lookup", got, again)
	}
	if _, err := w.Advance(ctx, c.p, stale); !errors.Is(err, app.ErrMissing) {
		t.Fatal("the stale signed event is visible", err)
	}
	if sends, lookups := c.authority.calls(); sends != 2 || lookups != 1 {
		t.Fatal("unexpected traffic", sends, lookups)
	}
	sealed := func(pool *pgxpool.Pool) (box []byte, stage string) {
		t.Helper()
		err := pool.QueryRow(ctx, `SELECT j.source_box||s.evidence_box,(SELECT e.stage FROM org_fiscal_event_steps e WHERE e.org_id=$1 AND e.operation_id=$2 ORDER BY e.revision DESC LIMIT 1)
			FROM org_fiscal_event_jobs j JOIN org_fiscal_event_steps s USING(org_id,operation_id) WHERE j.org_id=$1 AND j.operation_id=$2 AND s.stage='SIGNED'`, org, id).Scan(&box, &stage)
		if err != nil {
			t.Fatal(err)
		}
		return box, stage
	}
	before, source := sealed(c.x.f.Admin)
	after, destination := sealed(admin)
	if !bytes.Equal(before, after) || source != "SENDING" || destination != "MATCHED" {
		t.Fatal("the recovery changed the original", source, destination)
	}
}

func eventRestoreOperator(t *testing.T, ctx context.Context, admin *pgxpool.Pool, dsn string) *pgxpool.Pool {
	t.Helper()
	var empty bool
	if err := admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM public.fiscal_journal_permits)`).Scan(&empty); err != nil || !empty {
		t.Fatal("backup restored a permit")
	}
	var entropy [32]byte
	rand.Read(entropy[:])
	login, secret := "event_restore_"+hex.EncodeToString(entropy[:8]), hex.EncodeToString(entropy[8:])
	role := pgx.Identifier{login}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE ROLE "+role+" LOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '"+secret+"'"); err != nil {
		t.Fatal("isolated restore role")
	}
	conn, err := admin.Acquire(ctx)
	if err != nil {
		t.Fatal("cannot reserve cleanup connection")
	}
	t.Cleanup(func() {
		defer conn.Release()
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := conn.Exec(cleanup, "DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Error("remove restore operator")
		}
	})
	if change, err := migrate.GrantRuntime(ctx, dsn, roles.RuntimeGrants, roles.ServedGrants, login); err != nil || !change.Applied {
		t.Fatal("restore runtime grants", err)
	}
	if _, err = admin.Exec(ctx, "GRANT SELECT ON public.org_fiscal_event_jobs,public.org_fiscal_event_steps,public.fiscal_journal_permits TO "+role+
		"; GRANT INSERT(org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks,evidence_box) ON public.org_fiscal_event_steps TO "+role); err != nil {
		t.Fatal("grant private event journal")
	}
	cfg := admin.Config()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = login, secret
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("restored operator pool")
	}
	t.Cleanup(pool.Close)
	return pool
}
