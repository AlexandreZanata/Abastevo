//go:build integration

package adapters_test

import (
	"bytes"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// EMP-DOC-008 (B-BR-EMP-843): the reviewer of a cost sees which other costs of
// the same company carry the same receipt. Only a verified digest counts, the
// author never learns about it, another company never matches, and the match
// blocks no decision.
func TestReceiptMatchesReachTheReviewerAndBlockNothing(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test location")
	}
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join(filepath.Dir(source), "../../../../../contracts/openapi/v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx, d := x.deviceFixtureState, x.syncFixtureState
	router := chi.NewRouter()
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{63}, 32), Pool: fx.f.RuntimePool(t, 4), Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	author := incidentLogin(t, d.person, router)
	org := x.scope.OrgID().String()
	call := func(who matrixPerson, path string, body any, status int) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, "/v1/orgs/"+org+"/"+path, body, status, "", "", nil)
	}
	now := x.declaredNow(t)
	expense := func(at time.Time) string {
		t.Helper()
		op := x.directOp(t, d, at, nil)
		ack, err := x.processDirect(t, d, op)
		x.directAccepted(t, op, ack, err)
		return op.Snapshot().Entity.ID
	}
	first, second := expense(now), expense(now.Add(time.Microsecond))
	op := x.op(t, d, now, nil)
	ack, err := x.process(t, d, op)
	x.accepted(t, op, ack, err, 0, 1)
	fueling := op.Snapshot().Entity.ID
	// Every synthetic declaration has the same digest.
	receipt := func(links map[string]string) string {
		t.Helper()
		v := matrixDocumentDeclaration(t)
		call(author, "documents/uploads/create", v, 201)
		id := v["document_id"].(string)
		for target, kind := range links {
			call(author, "documents/"+id+"/links/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target": map[string]any{"kind": kind, "id": target}}, 201)
		}
		return id
	}
	store := func(id string) {
		t.Helper()
		for _, change := range []string{`storage_state='RECEIVED',storage_revision=2`, `storage_state='STORED',storage_revision=3`} {
			if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_documents SET `+change+` WHERE org_id=$1 AND id=$2`, org, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The matches of one cost: its identity and whether the document is the same one.
	matches := func(schema, path string) map[string]bool {
		t.Helper()
		view := call(owner, path+"/review/read", map[string]any{}, 200)
		if err := document.Components.Schemas[schema].Value.VisitJSON(view); err != nil {
			t.Fatal("actual review wire violates contract", schema, err)
		}
		found := map[string]bool{}
		items, _ := view["receipt_matches"].([]any)
		for _, item := range items {
			m := item.(map[string]any)
			if m["reporting_day"] == "" || m["paid_centavos"] == "" || m["state"] != "SUBMITTED" && m["state"] != "IN_REVIEW" {
				t.Fatal("match without its facts", m)
			}
			found[m["kind"].(string)+" "+m["cost_id"].(string)] = m["same_document"].(bool)
		}
		return found
	}
	expect := func(step string, got, want map[string]bool) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatal(step, got, want)
		}
		for cost, same := range want {
			if value, ok := got[cost]; !ok || value != same {
				t.Fatal(step, got, want)
			}
		}
	}
	const fuelingView, expenseView = "EnterpriseFuelingReviewView", "EnterpriseExpenseReviewView"
	fuelReceipt := receipt(map[string]string{fueling: "FUELING"})
	tollReceipt := receipt(map[string]string{first: "EXPENSE"})
	expect("a declared digest is not proved", matches(fuelingView, "fuelings/"+fueling), nil)
	store(fuelReceipt)
	expect("one of the two is stored", matches(fuelingView, "fuelings/"+fueling), nil)
	store(tollReceipt)
	expect("the fueling names the expense", matches(fuelingView, "fuelings/"+fueling), map[string]bool{"EXPENSE " + first: false})
	expect("the expense names the fueling", matches(expenseView, "expenses/"+first), map[string]bool{"FUELING " + fueling: false})
	expect("a cost without a receipt", matches(expenseView, "expenses/"+second), nil)
	if _, told := call(author, "expenses/"+first+"/mine/read", map[string]any{}, 200)["receipt_matches"]; told {
		t.Fatal("the author learned about the match")
	}
	call(author, "documents/"+fuelReceipt+"/links/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target": map[string]any{"kind": "EXPENSE", "id": second}}, 201)
	expect("one document on two costs", matches(fuelingView, "fuelings/"+fueling), map[string]bool{"EXPENSE " + first: false, "EXPENSE " + second: true})
	decide := func(path, decision string, sequence int, extra map[string]any) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": decision}
		for k, v := range extra {
			body[k] = v
		}
		call(owner, path+"/review/decide", body, 200)
	}
	decide("expenses/"+second, "OPEN", 1, nil)
	decide("expenses/"+second, "REJECT", 2, map[string]any{"reason": "Same receipt as the fueling"})
	expect("a rejected cost no longer counts", matches(fuelingView, "fuelings/"+fueling), map[string]bool{"EXPENSE " + first: false})
	decide("expenses/"+first, "OPEN", 1, nil)
	decide("expenses/"+first, "APPROVE", 2, nil)

	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	if err := database.WithOrgTx(t.Context(), fx.f.Runtime, other.scope, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM org_receipt_matches($1,'FUELING',$2)`, org, fueling).Scan(&n); err != nil || n != 0 {
			t.Fatal("another company read the match", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
