//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

func TestDriverRequestsWorkOnceOnAnOwnIncident(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := incidentFixture(t)
	d := x.syncFixtureState
	trip, started := x.startTrip(t, d)
	op := x.reportOp(t, d, damagePayload(x.vehicle.AssetID, trip), started.Add(time.Minute), nil)
	ack, err := x.process(t, d, op)
	x.reportAccepted(t, op, ack, err)
	fx := d.deviceFixtureState
	router, _ := auditorRouter(t, fx)
	driver := incidentLogin(t, d.person, router)
	other := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, other, "OWNER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + fx.scope.OrgID().String() + "/maintenance/requests/mine/"
	call := func(who matrixPerson, path string, body any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, base+path, body, status, code, "", nil)
	}
	read := map[string]any{"incident_id": reportOf(op)}
	if v := call(driver, "status", read, 200, ""); v["state"] != "AVAILABLE" {
		t.Fatal(v)
	}
	request := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "incident_id": reportOf(op)}
	call(other, "create", request, 404, "NOT_FOUND")
	first := call(driver, "create", request, 200, "")
	if first["state"] != "REQUESTED" || first["number"] == nil || first["replayed"] != false {
		t.Fatal(first)
	}
	if v := call(driver, "create", request, 200, ""); v["number"] != first["number"] || v["replayed"] != true {
		t.Fatal(v)
	}
	request["operation_id"] = onboardingID(t)
	if v := call(driver, "create", request, 200, ""); v["number"] != first["number"] {
		t.Fatal(v)
	}
	if v := call(driver, "status", read, 200, ""); v["number"] != first["number"] || v["description"] != nil || v["requester_membership_id"] != nil {
		t.Fatal(v)
	}
	call(other, "status", read, 404, "NOT_FOUND")
}

// BR-MAINT-016: while an order about a report is open, a new request about the
// same report joins it, whoever asks; a finished order does not hold it.
func TestARequestAboutAReportJoinsItsOpenOrder(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := incidentFixture(t)
	d := x.syncFixtureState
	trip, started := x.startTrip(t, d)
	op := x.reportOp(t, d, damagePayload(x.vehicle.AssetID, trip), started.Add(time.Minute), nil)
	ack, err := x.process(t, d, op)
	x.reportAccepted(t, op, ack, err)
	fx := d.deviceFixtureState
	router, _ := auditorRouter(t, fx)
	driver := incidentLogin(t, d.person, router)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + fx.scope.OrgID().String() + "/maintenance/"
	call := func(who matrixPerson, path string, body map[string]any) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, base+path, body, 200, "", "", nil)
	}
	ask := func(asset string) map[string]any {
		return call(owner, "work-orders/save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "CREATE", "asset_id": asset,
			"kind": "CORRECTIVE", "description": "Synthetic noise again", "origin_kind": "INCIDENT_REPORT", "origin_id": reportOf(op)})["result"].(map[string]any)
	}
	mine := func() map[string]any {
		return call(driver, "requests/mine/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "incident_id": reportOf(op)})
	}
	orders := func() int {
		return len(call(owner, "work-orders/list", map[string]any{})["work_orders"].([]any))
	}
	// Two managers ask at the same instant: one order.
	answers := make(chan map[string]any, 2)
	for range 2 {
		go func() { answers <- ask(x.vehicle.AssetID) }()
	}
	first, second := <-answers, <-answers
	if first["number"] != second["number"] || first["attached"] == second["attached"] || orders() != 1 {
		t.Fatal("two orders about one report", first, second, orders())
	}
	// The driver who reported it joins the order of the manager.
	if v := mine(); v["number"] != first["number"] || v["state"] != "REQUESTED" || orders() != 1 {
		t.Fatal("the driver opened another order", v, orders())
	}
	if other := ask(matrixAssignableAsset(t, fx, router, owner)); other["number"] == first["number"] {
		t.Fatal("an order of another asset joined", other)
	}
	// A finished order no longer covers the report.
	call(owner, "work-orders/save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "CANCEL", "work_order_id": first["work_order_id"], "revision": 1, "reason": "Synthetic mistake"})
	if v := mine(); v["number"] == first["number"] || v["state"] != "REQUESTED" || orders() != 3 {
		t.Fatal("a cancelled order still covered the report", v, orders())
	}
	if v := ask(x.vehicle.AssetID); v["attached"] != true || orders() != 3 {
		t.Fatal("the manager opened another order", v, orders())
	}
}

func TestAssignedDriverCanOnlyRequestAndManageOwnReservation(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := devicesFixture(t)
	router, _ := auditorRouter(t, fx)
	person := func(role string) matrixPerson {
		v := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, v, role, "ORG", "ACTIVE")
		return v
	}
	owner, driver, other := person("OWNER"), person("DRIVER"), person("DRIVER")
	asset := matrixAssignableAsset(t, fx, router, owner)
	base := "/v1/orgs/" + fx.scope.OrgID().String() + "/fleet/assets/" + asset + "/"
	call := func(who matrixPerson, path string, in map[string]any, want int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, base+path, in, want, code, "", nil)
	}
	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	stamp := func(offset time.Duration) string { return start.Add(offset).Format(time.RFC3339) }
	mine := "reservations/mine/"
	window := map[string]any{"starts_at": stamp(0), "ends_at": stamp(3 * time.Hour)}
	call(driver, mine+"list", window, 404, "NOT_FOUND")
	call(owner, "assignments/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "ADDITIONAL", "employee_ids": []string{driver.employee, other.employee}}, 201, "")
	req := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "purpose": "Synthetic arrangements", "starts_at": stamp(time.Hour), "ends_at": stamp(2 * time.Hour)}
	result := call(driver, mine+"request", req, 200, "")
	if result["state"] != "REQUESTED" || call(driver, mine+"request", req, 200, "")["replayed"] != true {
		t.Fatal(result)
	}
	id := result["reservation_id"].(string)
	cancel := func() map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "reservation_id": id}
	}
	call(other, mine+"cancel", cancel(), 404, "NOT_FOUND")
	call(owner, "reservations/"+id+"/confirm", map[string]any{"schema_version": 1, "operation_id": onboardingID(t)}, 200, "")
	if v := call(other, mine+"list", window, 200, ""); len(v["items"].([]any)) != 0 || len(v["free"].([]any)) != 2 {
		t.Fatal(v)
	}
	req["operation_id"] = onboardingID(t)
	call(other, mine+"request", req, 409, "RESERVATION_CONFLICT")
	if v := call(driver, mine+"list", window, 200, ""); len(v["items"].([]any)) != 1 || v["items"].([]any)[0].(map[string]any)["state"] != "CONFIRMED" {
		t.Fatal(v)
	}
	call(driver, mine+"cancel", cancel(), 200, "")
}
