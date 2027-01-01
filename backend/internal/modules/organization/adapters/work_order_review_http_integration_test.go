//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

func TestWorkOrderDecisionAndDocumentIsolationThroughCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := devicesFixture(t)
	router, _ := auditorRouter(t, fx)
	person := func(role string) matrixPerson {
		v := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, v, role, "ORG", "ACTIVE")
		return v
	}
	owner, admin, finance := person("OWNER"), person("ADMIN"), person("FINANCE")
	asset := matrixAssignableAsset(t, fx, router, owner)
	base := "/v1/orgs/" + fx.scope.OrgID().String() + "/maintenance/work-orders/"
	call := func(actor matrixPerson, path string, in map[string]any, want int, code string) map[string]any {
		t.Helper()
		if path == "save" || path == "review/decide" {
			in["schema_version"] = 1
			if in["operation_id"] == nil {
				in["operation_id"] = onboardingID(t)
			}
		}
		return matrixCall(t, fx, router, actor, base+path, in, want, code, "", nil)
	}
	wo := call(owner, "save", map[string]any{"action": "CREATE", "asset_id": asset, "kind": "CORRECTIVE", "description": "Synthetic service", "invoice_required": true}, 200, "")["result"].(map[string]any)["work_order_id"]
	read := func() map[string]any {
		t.Helper()
		list := call(owner, "list", map[string]any{}, 200, "")["work_orders"].([]any)
		if len(list) != 1 {
			t.Fatal("order list", len(list))
		}
		return list[0].(map[string]any)
	}
	save := func(action string, rev int) map[string]any {
		return map[string]any{"action": action, "revision": rev, "work_order_id": wo}
	}
	approve := func(rev int) map[string]any {
		return map[string]any{"decision": "APPROVE", "revision": rev, "work_order_id": wo, "reason": "Reviewed", "approved_cents": 50000}
	}
	reject := func(rev int) map[string]any {
		return map[string]any{"decision": "REJECT", "revision": rev, "work_order_id": wo, "reason": "Synthetic rejection"}
	}
	direct := save("APPROVE_DIRECT", 1)
	direct["selected_quote_cents"], direct["direct_limit_cents"] = 50000, 1000000
	call(owner, "save", direct, 409, "CONTROL_DISABLED")
	call(finance, "review/decide", approve(1), 409, "QUOTE_REQUIRED")
	quote := func(rev int) {
		in := save("QUOTE", rev)
		in["selected_quote_cents"], in["quote_valid_until"] = 50000, time.Now().UTC().Add(48*time.Hour).Format(time.DateOnly)
		call(admin, "save", in, 200, "")
	}
	quote(1)
	if order := read(); order["selector_membership_id"] != admin.member || order["quote_required"] != false || order["invoice_required"] != true {
		t.Fatal("selection or invoice policy not visible")
	}
	call(admin, "review/decide", approve(2), 409, "SELF_APPROVAL")
	changed := approve(2)
	changed["approved_cents"] = 100000
	call(finance, "review/decide", changed, 422, "VALIDATION_FAILED")
	call(finance, "review/decide", map[string]any{"decision": "RETURN", "revision": 2, "work_order_id": wo, "reason": "Please requote"}, 200, "")
	if order := read(); order["quote_required"] != true || order["selector_membership_id"] != nil || order["reason"] != "Please requote" {
		t.Fatal("returned selection was left approvable")
	}
	call(finance, "review/decide", approve(3), 409, "QUOTE_REQUIRED")
	quote(3)
	decision := approve(4)
	call(finance, "review/decide", decision, 200, "")
	if call(finance, "review/decide", decision, 200, "")["replayed"] != true {
		t.Fatal("review did not replay")
	}
	call(admin, "review/decide", decision, 409, "OPERATION_ID_REUSED")
	call(finance, "review/decide", reject(5), 409, "CONFLICT")
	call(owner, "save", save("START", 5), 200, "")
	other := devicesFixtureOn(t, legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags))
	outsider := owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	foreign, _ := auditorStoredDocument(t, other, router, outsider)
	colleague, _ := auditorStoredDocument(t, fx, router, admin)
	invoice, _ := auditorStoredDocument(t, fx, router, owner)
	complete := save("COMPLETE", 6)
	complete["lines"] = []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 50000}}
	complete["paid_cents"], complete["missing_reading_reason"] = 50000, "Synthetic display off"
	for _, id := range []string{foreign, colleague, onboardingID(t)} {
		complete["invoice_document_id"] = id
		call(owner, "save", complete, 404, "NOT_FOUND")
	}
	delete(complete, "invoice_document_id")
	call(owner, "save", complete, 200, "")
	call(finance, "review/decide", reject(7), 409, "CONFLICT")
	release := save("RELEASE_HOLD", 7)
	release["missing_reading_reason"] = "Synthetic display off"
	call(owner, "save", release, 200, "")
	closeOrder := save("CLOSE", 8)
	call(owner, "save", closeOrder, 409, "INVOICE_REQUIRED")
	closeOrder["invoice_document_id"] = foreign
	call(owner, "save", closeOrder, 404, "NOT_FOUND")
	closeOrder["invoice_document_id"] = invoice
	call(owner, "save", closeOrder, 200, "")
	call(finance, "review/decide", reject(9), 409, "CONFLICT")
	if order := read(); order["state"] != "CLOSED" || order["invoice_document_id"] != invoice || order["expense_id"] == nil {
		t.Fatal("closed order lost evidence or expense")
	}
	if items := call(finance, "review/list", map[string]any{}, 200, "")["work_orders"].([]any); len(items) != 0 {
		t.Fatal("closed order remained reviewable")
	}
}
