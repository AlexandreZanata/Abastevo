//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

// BR-MAINT-015: starting an order moves the report it treats to IN_TREATMENT
// with the order as the reason; completing it leaves the resolution to the
// handler, who reads the finished order with the report.
func TestStartingAnOrderTreatsItsReport(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	document, err := openapi3.NewLoader().LoadFromFile("../../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	x := incidentFixture(t)
	d := x.syncFixtureState
	trip, started := x.startTrip(t, d)
	var reports []string
	for i := range 3 {
		op := x.reportOp(t, d, damagePayload(x.vehicle.AssetID, trip), started.Add(time.Duration(i+1)*time.Minute), nil)
		ack, err := x.process(t, d, op)
		x.reportAccepted(t, op, ack, err)
		reports = append(reports, reportOf(op))
	}
	fx := d.deviceFixtureState
	router, _ := auditorRouter(t, fx)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	org := fx.scope.OrgID().String()
	ask := func(path string, body map[string]any) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, "/v1/orgs/"+org+path, body, 200, "", "", nil)
	}
	save := func(fields map[string]any) map[string]any {
		t.Helper()
		return ask("/maintenance/work-orders/save", advanceCommand(t, 0, fields))["result"].(map[string]any)
	}
	decide := func(report string, revision int, action, note string) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision, "action": action}
		if note != "" {
			body["note"] = note
		}
		ask("/incidents/reports/"+report+"/decide", body)
	}
	read := func(report string) map[string]any {
		t.Helper()
		got := ask("/incidents/reports/"+report+"/read", map[string]any{})
		if err := document.Components.Schemas["EnterpriseIncidentReportView"].Value.VisitJSON(got); err != nil {
			t.Fatal("the report violates its contract", err, got)
		}
		return got
	}
	start := func(report string) (order string, number any) {
		t.Helper()
		before := read(report)["revision"]
		created := save(map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "kind": "CORRECTIVE", "description": "Synthetic lamp", "origin_kind": "INCIDENT_REPORT", "origin_id": report})
		order = created["work_order_id"].(string)
		if got := read(report); got["revision"] != before {
			t.Fatal("the request alone treated the report", got)
		}
		plantRow(t, x.f, `UPDATE org_work_orders SET state='APPROVED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, order)
		command := advanceCommand(t, 0, map[string]any{"action": "START", "work_order_id": order, "revision": 2})
		ask("/maintenance/work-orders/save", command)
		if again := ask("/maintenance/work-orders/save", command); again["replayed"] != true {
			t.Fatal("the same start twice", again)
		}
		return order, created["number"]
	}

	decide(reports[1], 1, "ACKNOWLEDGE", "")
	decide(reports[2], 1, "TREAT", "Synthetic spare lamp mounted")
	for i, want := range []string{"2 TREAT REPORTED", "3 TREAT ACKNOWLEDGED"} {
		_, number := start(reports[i])
		got := read(reports[i])
		last := map[string]any{}
		for _, step := range got["history"].([]any) {
			last = step.(map[string]any)
		}
		if got["state"] != "IN_TREATMENT" || fmt.Sprint(last["revision"], " ", last["action"], " ", last["from_state"]) != want || last["actor_membership_id"] != owner.member ||
			last["note"] != fmt.Sprintf("Ordem de serviço nº %v iniciada.", number) {
			t.Fatal("the start did not treat the report", got)
		}
	}
	// A report that is already being treated keeps the words of its handler.
	order, number := start(reports[2])
	if got := read(reports[2]); got["revision"] != float64(2) || len(got["history"].([]any)) != 1 {
		t.Fatal("a second treatment was recorded", got)
	}

	// The end of the service resolves nothing; the handler reads it and decides.
	save(map[string]any{"action": "COMPLETE", "work_order_id": order, "revision": 3, "paid_cents": 10000, "missing_reading_reason": "Synthetic display off",
		"lines": []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 100000}}})
	got := read(reports[2])
	linked, _ := got["work_orders"].([]any)
	if got["state"] != "IN_TREATMENT" || len(linked) != 1 || fmt.Sprint(linked[0]) != fmt.Sprint(map[string]any{"work_order_id": order, "number": number, "state": "COMPLETED"}) {
		t.Fatal("the finished order is not with its report", got)
	}
	decide(reports[2], 2, "RESOLVE", "Synthetic lamp replaced")
	if got := read(reports[2]); got["state"] != "RESOLVED" {
		t.Fatal(got)
	}
}
