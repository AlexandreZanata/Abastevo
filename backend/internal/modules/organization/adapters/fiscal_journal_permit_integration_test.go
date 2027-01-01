//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// B-BR-FIS-042. Only the isolated administrator can establish an operator.
// Replacing a permit is atomic and cannot broaden a recovery login by union.
func journalPermit(t *testing.T, admin *pgxpool.Pool, login, family, org, operation, member string) {
	t.Helper()
	ctx := t.Context()
	if _, err := admin.Exec(ctx, "GRANT SELECT ON public.fiscal_journal_permits TO "+pgx.Identifier{login}.Sanitize()); err != nil {
		t.Fatal("grant local permit visibility")
	}
	mode := "PRIMARY"
	if org != "" || operation != "" || member != "" {
		mode = "RECOVERY"
	}
	tag, err := admin.Exec(ctx, `INSERT INTO public.fiscal_journal_permits
 (login_name,login_oid,database_name,database_oid,family,access_mode,org_id,operation_id,member_id,expires_at)
 SELECT r.rolname,r.oid,d.datname,d.oid,$2,$3,NULLIF($4::text,'')::uuid,NULLIF($5::text,'')::uuid,NULLIF($6::text,'')::uuid,
  clock_timestamp()+interval '15 minutes'
 FROM pg_catalog.pg_roles r,pg_catalog.pg_database d
 WHERE r.rolname=$1 AND r.rolcanlogin AND NOT r.rolsuper AND NOT r.rolbypassrls AND d.datname=current_database()
 ON CONFLICT (login_name,family) DO UPDATE SET
 login_oid=EXCLUDED.login_oid,database_name=EXCLUDED.database_name,database_oid=EXCLUDED.database_oid,
 access_mode=EXCLUDED.access_mode,org_id=EXCLUDED.org_id,operation_id=EXCLUDED.operation_id,
 member_id=EXCLUDED.member_id,expires_at=EXCLUDED.expires_at`, login, family, mode, org, operation, member)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("install local operator permit")
	}
}

func journalRevoke(t *testing.T, admin *pgxpool.Pool, login, family string) {
	t.Helper()
	tag, err := admin.Exec(t.Context(), `DELETE FROM public.fiscal_journal_permits WHERE login_name=$1 AND family=$2`, login, family)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("revoke local operator permit")
	}
}

// An otherwise capable worker cannot rely on a static grant after a restore.
func TestFiscalNFeJournalPermit(t *testing.T) {
	x := expenseSplitFixture(t)
	m := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, other, p, _ := nfeWorkers(t, x)
	c := nfeUnsignedApproval(t, x, m, 42)
	ctx, id, org := t.Context(), c.a.OperationID, p.Scope.OrgID().String()
	db := x.f.Admin
	login := w.Store.Pool.Config().ConnConfig.User
	journalRevoke(t, db, login, "NFE")
	denied := func() {
		t.Helper()
		if replay, err := w.Reserve(ctx, p, c.a, c.in); replay || !errors.Is(err, app.ErrLegalDenied) {
			t.Fatal("numbering without an active primary permit", err)
		}
	}
	denied()
	journalPermit(t, db, login, "DPS", "", "", "")
	denied()
	journalPermit(t, db, login, "NFE", org, id, p.Member)
	denied()
	for _, expr := range []string{"login_oid=0", "database_oid=0", "database_name='another_database'", "expires_at=clock_timestamp()-interval '1 second'"} {
		journalPermit(t, db, login, "NFE", "", "", "")
		if _, err := db.Exec(ctx, "UPDATE public.fiscal_journal_permits SET "+expr+" WHERE login_name=$1 AND family='NFE'", login); err != nil {
			t.Fatal("change permit identity")
		}
		denied()
	}
	nfeJournalCounts(t, x, [5]int{})
	nfeReserve(t, other, p, c)
	nfeProgress(t, other, p, id, dispatch.Signed)
	w.Submit = func(context.Context, []byte) ([]byte, error) { t.Fatal("stale backup sent a batch"); return nil, nil }
	if _, err := w.Advance(ctx, p, id); !errors.Is(err, app.ErrMissing) {
		t.Fatal("expired operator could see the invoice", err)
	}
	journalPermit(t, db, login, "NFE", org, id, p.Member)
	denied()
	if _, err := w.Advance(ctx, p, id); !errors.Is(err, app.ErrLegalDenied) {
		t.Fatal("observer consumed an unsent intent", err)
	}
	nfeJournalCounts(t, x, [5]int{1, 1, 1, 3, 1})
}
