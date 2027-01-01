//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
	"time"
)

const workOrderSave = "/maintenance/work-orders/save"

// executed stores an approved order that the workshop still holds, so the test
// sends its completion.
func (x payableState) executed(t *testing.T, asset string, approved int64) string {
	t.Helper()
	id := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,selected_quote_cents,approved_cents,hold_open,hold_started_at,started_at)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','IN_EXECUTION',$4,$5,$5,true,clock_timestamp()-interval '1 hour',clock_timestamp()-interval '1 hour')`,
		x.org, id, asset, x.owner.member, approved)
	return id
}

// BR-MAINT-020, BR-MONEY-005: the line total of the invoice is the total of the
// line, one centavo is rounding, and a larger difference warns and refuses
// nothing.
func TestWorkOrderLinesKeepTheInvoicedTotal(t *testing.T) {
	x := payableHTTP(t)
	asset := x.anotherVehicle(t)
	// 1.5 units at R$ 3.333 are R$ 5.00 by half up (499.95 centavos).
	line := func(total any) map[string]any {
		l := map[string]any{"kind": "PART", "quantity_milli": 1500, "unit_price_milli": 3333}
		if total != nil {
			l["line_total_cents"] = total
		}
		return l
	}
	for name, c := range map[string]struct {
		total          any
		paid, discount int64
		parts          int64
		warns          bool
	}{
		"computed":                       {nil, 500, 0, 500, false},
		"one centavo below the lines":    {nil, 499, 0, 500, false},
		"one centavo above the lines":    {nil, 480, 21, 500, false},
		"two centavos below the lines":   {nil, 498, 0, 500, true},
		"invoiced line one centavo more": {501, 501, 0, 501, false},
		"invoiced line above the price":  {520, 520, 0, 520, true},
		"invoiced line of nothing":       {0, 0, 0, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			order := x.executed(t, asset, 100_000)
			got := x.ask(t, x.owner, workOrderSave, advanceCommand(t, 1, map[string]any{"action": "COMPLETE", "missing_reading_reason": "Synthetic display off", "work_order_id": order, "lines": []any{line(c.total)}, "paid_cents": c.paid, "discount_cents": c.discount}), 200, "")["result"].(map[string]any)
			if got["parts_cents"] != float64(c.parts) || got["arithmetic_mismatch"] != c.warns {
				t.Fatal("completed order", got)
			}
			listed := x.ask(t, x.owner, "/maintenance/work-orders/list", map[string]any{"work_order_id": order}, 200, "")["work_orders"].([]any)[0].(map[string]any)
			if stored := listed["lines"].([]any)[0].(map[string]any)["line_total_cents"]; fmt.Sprint(stored) != fmt.Sprint(c.total) || listed["arithmetic_mismatch"] != c.warns {
				t.Fatal("stored line", stored, listed["arithmetic_mismatch"])
			}
			x.ask(t, x.owner, workOrderSave, advanceCommand(t, 2, map[string]any{"action": "RELEASE_HOLD", "missing_reading_reason": "Synthetic display off", "work_order_id": order}), 200, "")
			x.ask(t, x.owner, workOrderSave, advanceCommand(t, 3, map[string]any{"action": "CLOSE", "work_order_id": order}), 200, "")
		})
	}
	order := x.executed(t, asset, 100_000)
	x.ask(t, x.owner, workOrderSave, advanceCommand(t, 1, map[string]any{"action": "COMPLETE", "missing_reading_reason": "Synthetic display off", "work_order_id": order, "lines": []any{line(-1)}, "paid_cents": 500}), 422, "VALIDATION_FAILED")
}

// BR-MAINT-028, BR-MAINT-029, BR-MAINT-030: an order costs nothing until it
// closes. Then it is one expense of the paid total, with the unit and the cost
// centre that the vehicle had at its completion.
func TestClosedWorkOrderIsOneCostOfItsUnitAndCentre(t *testing.T) {
	x := payableHTTP(t)
	id := func(v map[string]any) string {
		for _, key := range []string{"id", "unit_id", "cost_centre_id"} {
			if s, ok := v[key].(string); ok {
				return s
			}
		}
		t.Fatal("created structure", v)
		return ""
	}
	unit := id(x.ask(t, x.owner, "/units/create", advanceCommand(t, 0, map[string]any{"name": "Synthetic yard", "code": "Y01"}), 201, ""))
	centre := id(x.ask(t, x.owner, "/cost-centres/create", advanceCommand(t, 0, map[string]any{"name": "Synthetic works", "code": "W01"}), 201, ""))
	asset := x.anotherVehicle(t)
	now := time.Now().UTC()
	moved := now.Add(-48 * time.Hour)
	// It left this unit two days ago and has neither unit nor centre now.
	plantRow(t, x.f, `INSERT INTO org_asset_unit_periods(org_id,asset_id,unit_id,valid_from,valid_to) VALUES($1,$2,$3,$4,$5)`, x.org, asset, unit, now.AddDate(-1, 0, 0), moved)
	plantRow(t, x.f, `INSERT INTO org_asset_cost_centre_periods(org_id,asset_id,cost_centre_id,valid_from,valid_to) VALUES($1,$2,$3,$4,$5)`, x.org, asset, centre, now.AddDate(-1, 0, 0), moved)

	costs := func(order string) string {
		return x.value(t, `SELECT concat_ws(' ',count(*),sum(company_centavos),min(unit_id::text),min(cost_centre_id::text)) FROM org_operating_cost_entries WHERE org_id=$1 AND source_id=$2`, order)
	}
	shown := func(dimension map[string]any) string {
		v := x.amends.kpis(t, dimension)["IND-011"]
		return fmt.Sprint(v["status"], " ", v["numerator"])
	}
	whole, unitOnly := map[string]any{"dimension": "ORG"}, map[string]any{"dimension": "UNIT", "dimension_id": unit}
	before, beforeUnit := shown(whole), shown(unitOnly)

	order := x.executed(t, asset, 100_000)
	x.ask(t, x.owner, workOrderSave, advanceCommand(t, 1, map[string]any{"action": "COMPLETE", "missing_reading_reason": "Synthetic display off", "work_order_id": order, "paid_cents": 85_000,
		"lines": []any{map[string]any{"kind": "PART", "quantity_milli": 1000, "unit_price_milli": 850_000}}}), 200, "")
	x.ask(t, x.owner, workOrderSave, advanceCommand(t, 2, map[string]any{"action": "RELEASE_HOLD", "missing_reading_reason": "Synthetic display off", "work_order_id": order}), 200, "")
	plantRow(t, x.f, `UPDATE org_work_orders SET completed_at=$3 WHERE org_id=$1 AND id=$2`, x.org, order, moved.Add(-time.Hour))
	if got := costs(order); got != "0" {
		t.Fatal("a completed order has a cost", got)
	}
	if got := shown(whole) + shown(unitOnly); got != before+beforeUnit {
		t.Fatal("a completed order changed the figures", got, before+beforeUnit)
	}

	// Two different closings at the same moment leave one expense.
	answers := make(chan int, 2)
	commands := []map[string]any{}
	for range 2 {
		commands = append(commands, advanceCommand(t, 3, map[string]any{"action": "CLOSE", "work_order_id": order}))
	}
	for _, c := range commands {
		go func() { status, _ := x.send(x.owner, workOrderSave, c); answers <- status }()
	}
	if a, b := <-answers, <-answers; a+b != 200+409 {
		t.Fatal("concurrent closings", a, b)
	}
	replayed := 0
	for _, c := range commands {
		if status, out := x.send(x.owner, workOrderSave, c); status == 200 && out["replayed"] == true {
			replayed++
		}
	}
	x.ask(t, x.owner, workOrderSave, advanceCommand(t, 4, map[string]any{"action": "CLOSE", "work_order_id": order}), 409, "CONFLICT")
	if got := costs(order); replayed != 1 || got != fmt.Sprintf("1 85000 %s %s", unit, centre) {
		t.Fatal("cost of the closed order", replayed, got)
	}
	if got := shown(whole); got == before {
		t.Fatal("the closed order is not in the figures", got)
	}
	if got := shown(unitOnly); got != "COMPUTED 85000" {
		t.Fatal("maintenance cost of the unit", got)
	}

	// A vehicle without a unit or a centre on that day invents none.
	loose := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,approved_cents,lines_json,paid_cents,completed_at)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','COMPLETED',$4,100000,'[{"kind":"PART","quantity_milli":1000,"unit_price_milli":850000}]',85000,$5)`, x.org, loose, asset, x.owner.member, moved.Add(time.Hour))
	x.ask(t, x.owner, workOrderSave, advanceCommand(t, 1, map[string]any{"action": "CLOSE", "work_order_id": loose}), 200, "")
	if got := costs(loose); got != "1 85000" {
		t.Fatal("cost without a place", got)
	}
}
