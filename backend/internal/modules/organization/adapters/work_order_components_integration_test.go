//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
)

// BR-MAINT-043,044,046. Each event belongs to exactly one component and
// order. Turning a control off never destroys earlier receipts.
func TestWorkOrderComponentHistoryAndControls(t *testing.T) {
	x := payableHTTP(t)
	const path = "/maintenance/work-orders/"
	const plans = "/maintenance/plans/"
	save := func(body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return x.ask(t, x.owner, path+"save", body, status, code)
	}
	action := func(name string) map[string]any { return advanceCommand(t, 0, map[string]any{"action": name}) }
	lookup := func(serial string) map[string]any {
		t.Helper()
		data := x.ask(t, x.owner, path+"list", map[string]any{"component_serial": serial}, 200, "")
		if err := x.schemas["EnterpriseF6WorkOrderList"].Value.VisitJSON(data); err != nil {
			t.Fatal(err)
		}
		return data["component"].(map[string]any)
	}
	if lookup("")["enabled"] != false {
		t.Fatal("components on by default")
	}
	matrixCall(t, x.deviceFixtureState, x.router, x.finance, x.base+path+"list", map[string]any{"component_serial": "B"}, 403, "FORBIDDEN", "maint.workorder.manage", nil)
	newOrder := func() string {
		return save(advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic change", "kind": "CORRECTIVE"}), 200, "")["result"].(map[string]any)["work_order_id"].(string)
	}
	order := newOrder()
	event := func(kind, serial, position string, revision int, id string) map[string]any {
		return advanceCommand(t, revision, map[string]any{"action": "COMPONENT_EVENT", "serial_number": serial, "component_id": id, "component_kind": "BATTERY", "component_event": map[string]any{"kind": kind, "cost_cents": 100}, "work_order_id": order, "asset_id": x.vehicle.AssetID, "position": position})
	}
	save(event("INSTALL", "B", "BOX", 0, ""), 409, "CONTROL_DISABLED")
	enable := action("ENABLE_COMPONENTS")
	save(enable, 200, "")
	if lookup("")["enabled"] != true {
		t.Fatal("components off after opt-in")
	}
	first := event("INSTALL", "  b   1 ", "box", 0, "")
	result := save(first, 200, "")["result"].(map[string]any)
	id := result["component_id"].(string)
	if save(first, 200, "")["replayed"] != true {
		t.Fatal("operation applied twice")
	}
	save(event("INSTALL", "OTHER", " box ", 0, ""), 409, "CONFLICT")
	save(event("INSTALL", "B 1", "SECOND", 0, ""), 409, "CONFLICT")
	changed := event("ROTATE", "B 1", "NEW", 1, id)
	changed["component_kind"] = "OTHER"
	save(changed, 409, "CONFLICT")
	save(event("ROTATE", "B 1", "NEW", 1, id), 200, "")
	save(event("REMOVE", "B 1", "", 2, id), 200, "")
	save(event("RETREAD", "B 1", "", 3, id), 422, "VALIDATION_FAILED")
	if h := lookup("b  1"); h["component_kind"] != "BATTERY" || h["state"] != "REMOVED" || h["revision"] != float64(3) || h["usage_status"] != "INSUFFICIENT_DATA" || h["distance_m"] != nil || h["usage_s"] != nil {
		t.Fatal("component history", h)
	}
	save(advanceCommand(t, 3, map[string]any{"action": "COMPONENT_SAVE", "component_id": id, "component_state": "INSTALLED"}), 409, "CONFLICT")
	save(action("ENABLE_TYRES"), 200, "")
	tyre := event("INSTALL", "B 1", "LEFT", 0, "")
	tyre["action"] = "TYRE_EVENT"
	tyre["tyre"] = tyre["component_event"]
	delete(tyre, "component_event")
	delete(tyre, "component_kind")
	save(tyre, 409, "CONFLICT")
	tyre["operation_id"] = onboardingID(t)
	tyre["serial_number"] = "T"
	save(tyre, 200, "")
	save(action("DISABLE_TYRES"), 200, "")
	if x.ask(t, x.owner, path+"list", map[string]any{"tyre_serial": "T"}, 200, "")["tyre"].(map[string]any)["enabled"] != false {
		t.Fatal("tyres still on")
	}
	save(action("DISABLE_COMPONENTS"), 200, "")
	if save(enable, 200, "")["replayed"] != true || lookup("B 1")["enabled"] != false {
		t.Fatal("replay turned it back on")
	}
	save(event("INSTALL", "B 1", "BOX", 3, id), 409, "CONTROL_DISABLED")
	save(action("ENABLE_COMPONENTS"), 200, "")
	save(event("INSTALL", "B 1", "BOX", 3, id), 200, "")
	save(event("REMOVE", "B 1", "", 4, id), 200, "")
	save(event("SCRAP", "B 1", "", 5, id), 200, "")
	save(event("INSTALL", "B 1", "BOX", 6, id), 422, "VALIDATION_FAILED")
	got := x.ask(t, x.owner, path+"list", map[string]any{"work_order_id": order}, 200, "")["work_orders"].([]any)[0].(map[string]any)
	lines := got["component_lines"].([]any)
	if len(lines) != 7 || lines[0].(map[string]any)["serial_number"] != "B 1" || lines[3].(map[string]any)["component_kind"] != "TYRE" || got["parts_cents"] != float64(0) {
		t.Fatal("component lines and charges", got)
	}
	mine := x.ask(t, x.owner, "/maintenance/requests/mine", map[string]any{}, 200, "")["requests"].([]any)[0].(map[string]any)
	if mine["component_lines"] != nil {
		t.Fatal("component exposed to requester")
	}
	save(action("ENABLE_PARTS"), 200, "")
	save(action("DISABLE_PARTS"), 200, "")
	save(advanceCommand(t, 0, map[string]any{"action": "PART_MOVEMENT", "part_name": "Synthetic", "part_code": "TEST", "part_unit": "UNIT", "part_amount_centavos": 1, "part_delta_milli": 10}), 409, "CONTROL_DISABLED")
	insurance := func() bool {
		return x.ask(t, x.owner, plans+"list", map[string]any{"insurance": true}, 200, "")["insurance_enabled"].(bool)
	}
	if insurance() {
		t.Fatal("insurance on by default")
	}
	x.ask(t, x.owner, plans+"save", action("ENABLE_INSURANCE"), 200, "")
	if !insurance() {
		t.Fatal("insurance off after activation")
	}
	x.ask(t, x.owner, plans+"save", action("DISABLE_INSURANCE"), 200, "")
	if insurance() {
		t.Fatal("insurance still enabled")
	}
	x.ask(t, x.owner, plans+"save", advanceCommand(t, 0, map[string]any{"action": "INSURANCE_SAVE", "policy_number": "Test 1", "insurer_name": "Synthetic", "asset_ids": []string{x.vehicle.AssetID}, "valid_from": "2026-01-01", "expiry_day": "2027-01-01"}), 409, "CONTROL_DISABLED")
}

func TestWorkOrderComponentInstallationRace(t *testing.T) {
	x := payableHTTP(t)
	path := x.base + "/maintenance/work-orders/save"
	call := func(fields map[string]any) map[string]any {
		return matrixCall(t, x.deviceFixtureState, x.router, x.owner, path, advanceCommand(t, 0, fields), 200, "", "", nil)
	}
	call(map[string]any{"action": "ENABLE_COMPONENTS"})
	order := call(map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic race", "kind": "CORRECTIVE"})["result"].(map[string]any)["work_order_id"]
	ch := make(chan int, 2)
	for _, serial := range []string{"A", "B"} {
		body := advanceCommand(t, 0, map[string]any{"action": "COMPONENT_EVENT", "component_kind": "PART", "component_event": map[string]any{"kind": "INSTALL", "cost_cents": 0}, "serial_number": serial, "position": "S", "asset_id": x.vehicle.AssetID, "work_order_id": order})
		go func() { ch <- matrixCallStatus(t, x.deviceFixtureState, x.router, x.owner, path, body) }()
	}
	if statuses := fmt.Sprint(<-ch, <-ch); statuses != "200 409" && statuses != "409 200" {
		t.Fatal("competing installations", statuses)
	}
}

// Usage is measured during installations only. Corrections made in the
// source meter immediately affect the component and gaps have no number.
func TestWorkOrderComponentObservedUsage(t *testing.T) {
	x := payableHTTP(t)
	x.since(t, 10)
	base := x.lastReading(t)
	const path = "/maintenance/work-orders/"
	write := func(fields map[string]any, revision int) map[string]any {
		t.Helper()
		return x.ask(t, x.owner, path+"save", advanceCommand(t, revision, fields), 200, "")["result"].(map[string]any)
	}
	write(map[string]any{"action": "ENABLE_COMPONENTS"}, 0)
	order := write(map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic engine", "kind": "CORRECTIVE"}, 0)["work_order_id"]
	var id string
	step := func(kind, position string, revision int) {
		t.Helper()
		id = write(map[string]any{"action": "COMPONENT_EVENT", "component_kind": "OTHER", "component_id": id, "position": position,
			"serial_number": "ENGINE", "asset_id": x.vehicle.AssetID, "work_order_id": order, "component_event": map[string]any{"kind": kind, "cost_cents": 0}}, revision)["component_id"].(string)
	}
	read := func() map[string]any {
		t.Helper()
		return x.ask(t, x.owner, path+"list", map[string]any{"component_serial": "ENGINE"}, 200, "")["component"].(map[string]any)
	}
	step("INSTALL", "REAR", 0)
	x.reads(t, base+200, 0)
	x.reads(t, base+500, 0)
	step("REMOVE", "", 1)
	x.reads(t, base+3000, 0)
	step("INSTALL", "FRONT", 2)
	x.reads(t, base+4000, 0)
	end := x.reads(t, base+4250, 0)
	step("REMOVE", "", 3)
	if got := read(); got["usage_status"] != "COMPUTED" || got["distance_m"] != float64(550) || got["usage_s"] != nil {
		t.Fatal("distance includes time uninstalled", got)
	}
	x.voids(t, end)
	if got := read(); got["usage_status"] != "INSUFFICIENT_DATA" || got["distance_m"] != nil {
		t.Fatal("voided end still counted", got)
	}
}
