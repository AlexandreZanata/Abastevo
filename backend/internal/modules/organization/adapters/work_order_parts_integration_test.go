//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
)

// BR-MAINT-045. The receipt, consumption at completion and one expense at
// closing all use the same part, the same organization and exact centavos.
func TestWorkOrderStockPartCostAndRetry(t *testing.T) {
	x := payableHTTP(t)
	const path = "/maintenance/work-orders/"
	const stock = "FILTER-TEST"
	receipt := func(quantity, amount int) map[string]any {
		return advanceCommand(t, 0, map[string]any{"action": "PART_MOVEMENT", "part_code": stock, "part_name": "Synthetic filter", "part_unit": "UNIT", "part_delta_milli": quantity, "part_amount_centavos": amount})
	}
	read := func() map[string]any {
		t.Helper()
		got := x.ask(t, x.owner, path+"list", map[string]any{"part_code": stock}, 200, "")
		if err := x.schemas["EnterpriseF6WorkOrderList"].Value.VisitJSON(got); err != nil {
			t.Fatal(err)
		}
		return got["part"].(map[string]any)
	}
	save := func(b map[string]any, status int, reason string) map[string]any {
		t.Helper()
		return x.ask(t, x.owner, path+"save", b, status, reason)
	}
	order := func() string {
		t.Helper()
		id := onboardingID(t)
		plantRow(t, x.f, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,approved_cents,started_at) VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','IN_EXECUTION',$4,1500,clock_timestamp())`, x.org, id, x.vehicle.AssetID, x.owner.member)
		return id
	}
	consume := func(id string, qty, price int) map[string]any {
		return advanceCommand(t, 1, map[string]any{"action": "COMPLETE", "work_order_id": id, "paid_cents": price + 500, "missing_reading_reason": "Synthetic display off", "lines": []map[string]any{
			{"kind": "PART", "part_code": stock, "part_unit": "UNIT", "quantity_milli": qty, "line_total_cents": price},
			{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 5000},
		}})
	}
	id := order()
	if read()["enabled"] != false {
		t.Fatal("parts enabled by default")
	}
	save(consume(id, 1000, 101), 409, "CONTROL_DISABLED")
	save(advanceCommand(t, 0, map[string]any{"action": "ENABLE_PARTS"}), 200, "")
	if got := read(); got["enabled"] != true || got["revision"] != float64(0) {
		t.Fatal("unexpected balance", got)
	}
	matrixCall(t, x.deviceFixtureState, x.router, x.finance, x.base+path+"list", map[string]any{"part_code": stock}, 403, "FORBIDDEN", "maint.workorder.manage", nil)
	a := receipt(1000, 100)
	save(a, 200, "")
	if save(a, 200, "")["replayed"] != true {
		t.Fatal("duplicate stock receipt")
	}
	save(receipt(2000, 202), 200, "")
	wrong := receipt(1000, 120)
	wrong["part_unit"] = "LITRE"
	save(wrong, 422, "VALIDATION_FAILED")
	save(receipt(-1000, 100), 422, "VALIDATION_FAILED")
	save(receipt(0, 100), 422, "VALIDATION_FAILED")
	save(receipt(1, -1), 422, "VALIDATION_FAILED")
	absent := receipt(1000, 0)
	delete(absent, "part_amount_centavos")
	save(absent, 422, "VALIDATION_FAILED")
	save(consume(id, 3001, 302), 422, "VALIDATION_FAILED")
	save(consume(id, 1000, 100), 409, "CONFLICT")
	forged := consume(id, 1000, 101)
	forged["lines"].([]map[string]any)[0]["unit_price_milli"] = 5
	save(forged, 422, "VALIDATION_FAILED")
	repeated := consume(id, 1000, 101)
	lines := repeated["lines"].([]map[string]any)
	repeated["lines"] = append(lines, lines[0])
	save(repeated, 422, "VALIDATION_FAILED")
	rollback := consume(id, 1000, 101)
	delete(rollback, "missing_reading_reason")
	save(rollback, 422, "READING_REQUIRED")
	if got := read(); got["quantity_milli"] != float64(3000) || got["value_centavos"] != float64(302) || got["revision"] != float64(2) {
		t.Fatal("failed movement changed inventory", got)
	}
	done := consume(id, 1000, 101)
	result := save(done, 200, "")["result"].(map[string]any)
	if result["parts_cents"] != float64(101) || result["arithmetic_mismatch"] != false || save(done, 200, "")["replayed"] != true {
		t.Fatal("cost of issued part", result)
	}
	if got := x.value(t, `SELECT concat_ws(' ', lines_json->0->>'part_code',lines_json->0->>'line_total_cents',parts_cents,(SELECT count(*) FROM org_operating_cost_entries WHERE org_id=$1 AND work_order_id=$2)) FROM org_work_orders WHERE org_id=$1 AND id=$2`, id); got != "FILTER-TEST 101 101 0" {
		t.Fatal("order lines and costs", got)
	}
	// The driver can track their request without reading inventory keys.
	mine := x.ask(t, x.owner, "/maintenance/requests/mine", map[string]any{}, 200, "")["requests"].([]any)[0].(map[string]any)
	line := mine["lines"].([]any)[0].(map[string]any)
	if mine["id"] != id || line["part_code"] != nil || line["part_unit"] != nil {
		t.Fatal("stock reference exposed through a personal request", line)
	}
	// Restarting replaces the labour, not the issue already charged to stock.
	x.step(t, id, 2, "START", nil, 200, "")
	reworked := x.step(t, id, 3, "COMPLETE", map[string]any{"paid_cents": 601, "missing_reading_reason": "Synthetic display off",
		"lines": []any{map[string]any{"kind": "SERVICE", "quantity_milli": 1000, "unit_price_milli": 5000}}}, 200, "")
	if reworked["parts_cents"] != float64(101) || reworked["arithmetic_mismatch"] != false {
		t.Fatal("restarted order lost its stock lines", reworked)
	}
	x.step(t, id, 4, "RELEASE_HOLD", map[string]any{"missing_reading_reason": "Synthetic display off"}, 200, "")
	closeOrder := advanceCommand(t, 5, map[string]any{"action": "CLOSE", "work_order_id": id})
	save(closeOrder, 200, "")
	if save(closeOrder, 200, "")["replayed"] != true {
		t.Fatal("close replay")
	}
	if got := x.value(t, `SELECT concat_ws(' ',count(*),sum(company_centavos)) FROM org_operating_cost_entries WHERE org_id=$1 AND work_order_id=$2`, id); got != "1 601" {
		t.Fatal("posted cost", got)
	}
	if got := read(); got["quantity_milli"] != float64(2000) || got["value_centavos"] != float64(201) {
		t.Fatal("stock after first issue", got)
	}
	// Two separate orders cannot spend the same remaining stock.
	status := make(chan int, 2)
	for _, orderID := range []string{order(), order()} {
		body := consume(orderID, 2000, 201)
		go func() {
			status <- matrixCallStatus(t, x.deviceFixtureState, x.router, x.owner, x.base+path+"save", body)
		}()
	}
	if results := fmt.Sprint(<-status, <-status); results != "200 422" && results != "422 200" {
		t.Fatal("competing consumers", results)
	}
	if got := read(); got["quantity_milli"] != float64(0) || got["value_centavos"] != float64(0) || got["revision"] != float64(4) {
		t.Fatal("final stock", got)
	}
	// A rounded average price is only a display value. Applying it back
	// to a large quantity must never change the exact stock valuation.
	save(receipt(100000, 104), 200, "")
	exact := save(consume(order(), 100000, 104), 200, "")["result"].(map[string]any)
	if exact["parts_cents"] != float64(104) || exact["arithmetic_mismatch"] != false {
		t.Error("rounded the average twice", exact)
	}
}

// An incompatible receipt must never turn kilograms into litres or replace
// the inventory balance with a different unit.
func TestWorkOrderStockPartRefusesMixedUnits(t *testing.T) {
	x := payableHTTP(t)
	receipt := func(unit string, status int, reason string) {
		t.Helper()
		fields := map[string]any{"action": "PART_MOVEMENT", "part_code": "SYN-PAINT", "part_name": "Synthetic paint", "part_unit": unit, "part_delta_milli": 1000, "part_amount_centavos": 200}
		x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 0, fields), status, reason)
	}
	receipt("KG", 200, "")
	receipt("LITRE", 422, "VALIDATION_FAILED")
	if got := x.value(t, `SELECT concat_ws(' ',unit,quantity_milli,value_centavos) FROM org_parts_stock_items WHERE org_id=$1 AND code='SYN-PAINT'`); got != "KG 1000 200" {
		t.Fatal("mixed measurement units", got)
	}
}
