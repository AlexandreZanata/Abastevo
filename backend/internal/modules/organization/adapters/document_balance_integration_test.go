//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	documentpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/adapters"
	docapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/application"
	docdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain"
	expensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters"
	fuelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Only the synthetic scenario names an allocator. The deployed role matrix
// deliberately gives doc.document.allocate to no role, including OWNER.
type scenarioAllocator struct {
	docapp.Authority
	actor docapp.Actor
}

func (a scenarioAllocator) CheckDocumentTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor docapp.Actor, policy access.Policy, facts docapp.Facts) error {
	if policy == docapp.AllocatePolicy() && actor == a.actor {
		policy = docapp.ConferPolicy()
	}
	return a.Authority.CheckDocumentTx(ctx, tx, scope, actor, policy, facts)
}

func TestDocumentAllocationVAL12SerializesRemainingBalance(t *testing.T) {
	x := expenseFixture(t)
	fx := x.deviceFixtureState
	linkGrants(t, fx)
	if _, err := x.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_document_balances TO "+pgx.Identifier{x.f.RuntimeRole}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	d := x.syncFixtureState
	op := x.op(t, d, x.declaredNow(t), nil)
	if ack, err := x.process(t, d, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal(err, ack.Result())
	}
	fueling := op.Snapshot().Entity.ID
	direct := func(amount string) string {
		op := x.directOp(t, d, x.declaredNow(t), func(_, p map[string]any) { p["paid_total"], p["company_amount"] = amount, amount })
		ack, err := x.processDirect(t, d, op)
		x.directAccepted(t, op, ack, err)
		return op.Snapshot().Entity.ID
	}
	first, second, other := direct("30000"), direct("8000"), direct("7350")
	router := chi.NewRouter()
	accounts := *x.accounts
	accounts.Store = accountpg.NewPGStore(x.f.Runtime)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{38}, 32), Pool: x.f.Runtime, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	author := incidentLogin(t, d.person, router)
	doc := matrixStoredDocument(t, fx, router, author)
	org := x.scope.OrgID().String()
	path := "/v1/orgs/" + org + "/documents/" + doc
	link := func(kind, id string) {
		matrixCall(t, fx, router, author, path+"/links/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target": map[string]any{"kind": kind, "id": id}}, 201, "", "", nil)
	}
	link("FUELING", fueling)
	for _, id := range []string{first, second, other} {
		link("EXPENSE", id)
	}
	catalog, err := audit.NewCatalog(documentpg.AuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	auth := documentpg.CurrentAuthority{Source: accesspg.NewStore(x.f.Runtime), Now: time.Now}
	store := &documentpg.Store{Pool: x.f.Runtime, Authority: auth, Audit: auditpg.NewStore(x.f.Runtime, catalog),
		Targets: docapp.Targets{docdomain.Fueling: fuelpg.FuelingDocumentTargets{}, docdomain.Expense: expensepg.ExpenseDocumentTargets{}}}
	owner := docapp.Actor{AccountID: x.actor.AccountID, MembershipID: fx.member, Channel: "web"}
	cmd := func(rev, amount int64, kind docdomain.TargetKind, id string) docapp.Allocation {
		return docapp.Allocation{OperationID: onboardingID(t), DocumentID: doc, ExpectedRevision: rev, Total: 97350, Centavos: amount, Target: docapp.TargetRef{Kind: kind, ID: id}}
	}
	run := func(c docapp.Allocation) (docapp.Balance, error) {
		return store.Allocate(t.Context(), x.scope, owner, c)
	}
	assertWaiting := func(state string, amount string, missing int64) {
		t.Helper()
		if err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			rows, err := intelligence.New(tx).UnreconciledDocuments(t.Context(), org)
			if err != nil {
				return err
			}
			if state == "" {
				if len(rows) != 0 {
					t.Errorf("fully reconciled document still waiting: %+v", rows)
				}
				return nil
			}
			if len(rows) != 1 || rows[0].ReconciliationState != state || rows[0].TotalCentavos != amount || rows[0].MissingTotals != missing || rows[0].Documents != 1 {
				t.Errorf("unreconciled amount or coverage: %+v", rows)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	assertWaiting("UNALLOCATED", "0", 1)
	initial := cmd(0, 0, "", "")
	if out, err := run(initial); err != nil || out.State != "UNALLOCATED" || out.Remaining != 97350 {
		t.Fatal(out, err)
	}
	assertWaiting("UNALLOCATED", "97350", 0)
	foreign := fx.f.Organizations[1].Scope(t)
	if _, err := store.Allocate(t.Context(), foreign, owner, initial); !errors.Is(err, docapp.ErrNotFound) {
		t.Fatalf("foreign balance: %v", err)
	}
	one := cmd(1, 60000, docdomain.Fueling, fueling)
	if _, err := run(one); err == nil {
		t.Fatal("an unassigned permission authorized the owner")
	}
	store.Authority = scenarioAllocator{auth, owner}
	bad := one
	bad.Target.ID = onboardingID(t)
	if _, err := run(bad); !errors.Is(err, docapp.ErrNotFound) {
		t.Fatalf("missing target: %v", err)
	}
	if _, err := x.f.Admin.Exec(t.Context(), `ALTER TABLE org_document_balances ADD CONSTRAINT fixture_refusal CHECK (revision<2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := run(one); !errors.Is(err, docapp.ErrConflict) {
		t.Fatal("expected failed allocation", err)
	}
	if _, err := x.f.Admin.Exec(t.Context(), `ALTER TABLE org_document_balances DROP CONSTRAINT fixture_refusal`); err != nil {
		t.Fatal(err)
	}
	assertWaiting("UNALLOCATED", "97350", 0)
	if out, err := run(one); err != nil || out.Remaining != 37350 || out.Replayed {
		t.Fatal(out, err)
	}
	if out, err := run(cmd(2, 30000, docdomain.Expense, first)); err != nil || out.Remaining != 7350 || out.State != "PARTIALLY_ALLOCATED" {
		t.Fatal(out, err)
	}
	if _, err := run(cmd(3, 8000, docdomain.Expense, second)); !errors.Is(err, docapp.ErrConflict) {
		t.Fatal("over-allocation", err)
	}
	if out, err := run(one); err != nil || !out.Replayed || out.Remaining != 37350 {
		t.Fatal("old reply", out, err)
	}
	changed := one
	changed.Centavos++
	if _, err := run(changed); !errors.Is(err, docapp.ErrOperationReused) {
		t.Fatal("key rebound", err)
	}
	assertWaiting("PARTIALLY_ALLOCATED", "97350", 0)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, target := range []string{second, other} {
		c := cmd(3, 7350, docdomain.Expense, target)
		go func() {
			<-start
			out, err := run(c)
			if err == nil && (out.State != "RECONCILED" || out.Remaining != 0 || out.Allocated != 97350) {
				err = errors.New("incorrect final balance")
			}
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, docapp.ErrConflict) || b == nil && errors.Is(a, docapp.ErrConflict)) {
		t.Fatalf("racing allocations: %v %v", a, b)
	}
	assertWaiting("", "", 0)
	var events, steps, costs int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='document.balance.recorded'),(SELECT count(*) FROM org_document_balances WHERE org_id=$1),(SELECT count(*) FROM org_expenses WHERE org_id=$1)`, org).Scan(&events, &steps, &costs); err != nil || events != 4 || steps != 4 || costs != 4 {
		t.Fatal("effects", events, steps, costs, err)
	}
}

func TestDocumentBalanceOverTheCompanyAPI(t *testing.T) {
	d := newDocumentHTTP(t)
	fx, router := d.fx, d.router
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_document_balances TO "+pgx.Identifier{fx.f.RuntimeRole}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	driver := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, driver, "DRIVER", "ORG", "ACTIVE")
	id := matrixStoredDocument(t, fx, router, owner)
	base := "/v1/orgs/" + d.org + "/documents/" + id
	initial := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "total_centavos": "97350"}
	call := func(user matrixPerson, suffix string, body any, status int, code, key string) map[string]any {
		return matrixCall(t, fx, router, user, base+suffix, body, status, code, key, nil)
	}
	call(driver, "/balance/read", map[string]any{}, 403, "FORBIDDEN", "doc.document.confer")
	if out := call(owner, "/balance/read", map[string]any{}, 200, "", ""); out["balance"] != nil {
		t.Fatal("an unknown amount became a known zero")
	}
	call(driver, "/amount/record", initial, 403, "FORBIDDEN", "doc.document.confer")
	for _, bad := range []string{"-1", "097350", "1.5", "1000000000001", "1e3", " 3"} {
		call(owner, "/amount/record", map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "total_centavos": bad}, 422, "VALIDATION_FAILED", "")
	}
	for _, replay := range []bool{false, true} {
		out := call(owner, "/amount/record", initial, 201, "", "")
		if out["replayed"] != replay || out["total_centavos"] != "97350" || out["remaining_centavos"] != "97350" || out["state"] != "UNALLOCATED" {
			t.Fatal("unexpected balance")
		}
	}
	check := call(owner, "/balance/read", map[string]any{}, 200, "", "")
	if v, ok := check["balance"].(map[string]any); !ok || v["total_centavos"] != "97350" {
		t.Fatal("stored amount lost")
	}
	call(owner, "/allocations/create", map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "revision": 1, "total_centavos": "97350", "line_centavos": "30000", "target": map[string]any{"kind": "EXPENSE", "id": onboardingID(t)}}, 403, "FORBIDDEN", "doc.document.allocate")
}
