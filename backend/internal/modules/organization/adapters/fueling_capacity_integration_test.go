//go:build integration

package adapters_test

import (
	"bytes"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
)

// BR-FUEL-015, B-BR-EMP-642, BUC-EMP-351: a quantity above the tank plus the
// tolerance is stored with a warning that the reviewer must answer. The limit
// is the one in force at storage, for the original and for each correction.
func TestFuelingAboveTheTankIsStoredWithAWarningTheReviewerAnswers(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx, d := x.deviceFixtureState, x.syncFixtureState
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{48}, 32), Pool: fx.f.Runtime, Accounts: fx.accounts}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(router)
	t.Cleanup(server.Close)
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	signed := meterIntakeHTTPFixture{syncFixtureState: d, server: server, path: base + "/sync/operations"}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	post := func(path string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, base+path, body, status, code, "", nil)
	}
	decide := func(id, kind string, sequence int, notes map[string]any, status int, code string) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": kind, "reason": ""}
		if kind == "RETURN" {
			body["reason"] = "Synthetic quantity check"
		}
		if notes != nil {
			body["warning_notes"] = notes
		}
		post("/fuelings/"+id+"/review/decide", body, status, code)
	}
	warned := func(id string, want ...string) {
		t.Helper()
		var got []string
		for _, code := range post("/fuelings/"+id+"/review/read", map[string]any{}, 200, "")["warnings"].([]any) {
			got = append(got, code.(string))
		}
		if !slices.Equal(got, want) {
			t.Fatal("capacity warning", id, got, want)
		}
	}
	// Each total is different, so no fueling looks like a repeated one.
	total := 100
	purchase := func(quantity, product string) string {
		t.Helper()
		total++
		op := x.op(t, d, x.declaredNow(t), func(e, p map[string]any) {
			missing("Synthetic dark panel")(e, p)
			if quantity == "210001" {
				p["tank_number"], p["tank_reason"] = 1, "Synthetic capacity check"
			}
			p["quantity"], p["product"], p["paid_total"], p["unit_price"], p["unit_price_text"] = quantity, product, strconv.Itoa(total), nil, nil
		})
		if ack := signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("purchase refused", ack.Result(), ack.Code())
		}
		return op.Snapshot().Entity.ID
	}
	correct := func(id string, revision int, quantity string) {
		t.Helper()
		op := syncHTTPOperation(t, fx, d.source.EnrollmentID, func(raw map[string]any) {
			raw["type"], raw["entity"] = "fueling.correct", map[string]any{"type": "fueling", "id": id, "expected_revision": revision}
			raw["occurred_at"] = time.Now().UTC().Format(time.RFC3339Nano)
			raw["payload"] = map[string]any{"quantity": quantity, "paid_total": "100", "fill": "FULL", "receipt_document_id": nil}
		})
		if ack := signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("correction refused", ack.Result(), ack.Code())
		}
	}

	// The 200 L tank takes 210 L with the 5 % tolerance.
	warned(purchase("210000", "DIESEL_S10"))
	over := purchase("210001", "DIESEL_S10")
	warned(over, "OVER_CAPACITY")
	checkDeclaration := func() {
		view := post("/fuelings/"+over+"/review/read", map[string]any{}, 200, "")
		if view["tank_number"] != float64(1) || view["tank_reason"] != "Synthetic capacity check" {
			t.Fatal("review lost the original tank declaration")
		}
	}
	checkDeclaration()
	// A product no tank accepts has no tank to exceed.
	warned(purchase("900000", "DIESEL_S500"), "PRODUCT_NOT_ACCEPTED")

	decide(over, "OPEN", 1, nil, 200, "")
	decide(over, "APPROVE", 2, nil, 422, "VALIDATION_FAILED")
	decide(over, "RETURN", 2, nil, 200, "")
	correct(over, 1, "209000")
	checkDeclaration()
	warned(over)
	decide(over, "OPEN", 4, nil, 200, "")
	decide(over, "RETURN", 5, nil, 200, "")

	// A smaller tank and a wider tolerance apply to the next fueling only.
	for _, change := range []string{
		`UPDATE org_asset_tanks SET capacity=100000 WHERE org_id=$1`,
		`INSERT INTO org_finding_settings(org_id,tank_tolerance_percent) VALUES($1,10) ON CONFLICT(org_id) DO UPDATE SET tank_tolerance_percent=10`,
	} {
		if _, err := fx.f.Admin.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,false)`, org); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.f.Admin.Exec(t.Context(), change, org); err != nil {
			t.Fatal(err)
		}
	}
	correct(over, 2, "210001")
	warned(over, "OVER_CAPACITY")
	decide(over, "OPEN", 7, nil, 200, "")
	decide(over, "APPROVE", 8, map[string]any{"OVER_CAPACITY": "Synthetic auxiliary tank confirmed"}, 200, "")
	warned(purchase("110000", "DIESEL_S10"))
	warned(purchase("110001", "DIESEL_S10"), "OVER_CAPACITY")

	// Each fueling still has one cost, and no caller can choose its limit.
	var proved bool
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_expenses WHERE org_id=$1)=5 AND
 (SELECT array_agg(tank_limit ORDER BY tank_limit) FROM org_fuelings WHERE org_id=$1 AND tank_limit IS NOT NULL)=ARRAY[110000,110000,210000,210000]::bigint[]`, org).Scan(&proved); err != nil || !proved {
		t.Fatal("stored limits", err)
	}
}
