//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	intelligencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// completedOrder stores one executed order with its approved and paid totals.
func (x payableState) completedOrder(t *testing.T, approved, paid any, tolerance int) string {
	t.Helper()
	order := onboardingID(t)
	if err := supplierAdminExec(t, x.f.Admin, x.org, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,approved_cents,tolerance_percent,lines_json,paid_cents,completed_at)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','COMPLETED',$4,$5,$6,'[{"kind":"PART","quantity_milli":1000,"unit_price_milli":1000000}]',$7,clock_timestamp())`,
		x.org, order, x.vehicle.AssetID, x.owner.member, approved, tolerance, paid); err != nil {
		t.Fatal(err)
	}
	return order
}

// BR-MAINT-027: an order whose paid total is above the approved one plus its
// tolerance is not closed and posts no expense. The limit itself still closes.
func TestWorkOrderAboveItsApprovedTotalIsNotClosed(t *testing.T) {
	x := payableHTTP(t)
	const orders = "/maintenance/work-orders/save"
	create := func(fields map[string]any, status int, code string) any {
		body := map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic repair"}
		for k, v := range fields {
			body[k] = v
		}
		got, _ := x.ask(t, x.owner, orders, advanceCommand(t, 0, body), status, code)["result"].(map[string]any)
		return got["work_order_id"]
	}
	for _, c := range []struct {
		fields map[string]any
		want   string
	}{{nil, "10"}, {map[string]any{"tolerance_percent": 0}, "0"}, {map[string]any{"tolerance_percent": 30}, "30"}} {
		if got := x.value(t, `SELECT tolerance_percent::text FROM org_work_orders WHERE org_id=$1 AND id=$2`, create(c.fields, 200, "")); got != c.want {
			t.Error("tolerance", got, "want", c.want)
		}
	}
	create(map[string]any{"tolerance_percent": 31}, 422, "VALIDATION_FAILED")
	create(map[string]any{"tolerance_percent": -1}, 422, "VALIDATION_FAILED")

	for _, c := range []struct {
		tolerance, limit int
	}{{10, 110_000}, {0, 100_000}, {30, 130_000}} {
		stored := func(order string) string {
			return x.value(t, `SELECT concat_ws(' ',state,revision,(SELECT count(*) FROM org_operating_cost_entries WHERE org_id=$1 AND source_id=$2)) FROM org_work_orders WHERE org_id=$1 AND id=$2`, order)
		}
		above := x.completedOrder(t, 100_000, c.limit+1, c.tolerance)
		x.ask(t, x.owner, orders, advanceCommand(t, 1, map[string]any{"action": "CLOSE", "work_order_id": above}), 409, "OVERRUN_NOT_APPROVED")
		if got := stored(above); got != "COMPLETED 1 0" {
			t.Error("a refused order changed", c.tolerance, got)
		}
		exact := x.completedOrder(t, 100_000, c.limit, c.tolerance)
		x.ask(t, x.owner, orders, advanceCommand(t, 1, map[string]any{"action": "CLOSE", "work_order_id": exact}), 200, "")
		if got := stored(exact); got != "CLOSED 2 1" {
			t.Error("the limit did not close", c.tolerance, got)
		}
	}
}

// BR-TRUTH-003: the complete package leaves the cell of an unknown paid total
// empty. A zero there is a total that somebody recorded.
func TestCompletePackageLeavesAnUnknownPaidTotalEmpty(t *testing.T) {
	x := payableHTTP(t)
	orders := map[string]string{x.completedOrder(t, nil, nil, 10): "", x.completedOrder(t, nil, 0, 10): "0", x.completedOrder(t, nil, 85_000, 10): "85000"}
	file, err := reportContent(t, x.legalFixtureState, intelligencepg.FullOrganizationZIPKind, databaseInstant(t, x.legalFixtureState), exports.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(file.Bytes), int64(len(file.Bytes)))
	if err != nil {
		t.Fatal(err)
	}
	table, err := archive.Open("work_orders.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(table).ReadAll()
	if err != nil || len(rows) != len(orders)+1 {
		t.Fatal("work orders", len(rows), err)
	}
	paid := slices.Index(rows[0], "paid_cents")
	for _, row := range rows[1:] {
		want, known := orders[row[0]]
		if !known || row[paid] != want {
			t.Errorf("paid total %q, want %q", row[paid], want)
		}
	}
}

// BR-MAINT-021: every quote of an order stays as it was given, the one that an
// earlier server stored on the order too, and exactly one is under approval.
func TestQuotesOfAnOrderStayAsHistory(t *testing.T) {
	x := payableHTTP(t)
	var shops []string
	for _, name := range []string{"A", "B"} {
		shop := onboardingID(t)
		x.ask(t, x.owner, "/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": shop, "kinds": []string{"WORKSHOP"}, "name": "Synthetic workshop " + name}, 201, "")
		shops = append(shops, shop)
	}
	order := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,supplier_id,selected_quote_cents,quote_valid_until,revision)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','QUOTED',$4,$5,70000,'2099-01-31',2)`, x.org, order, x.vehicle.AssetID, x.owner.member, shops[0])
	quote := func(revision int, fields map[string]any) {
		maps.Copy(fields, map[string]any{"action": "QUOTE", "work_order_id": order})
		x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, revision, fields), 200, "")
	}
	offer := func(shop string, parts int) map[string]any {
		return map[string]any{"supplier_id": shop, "parts": "Synthetic pads", "parts_cents": parts, "service": "", "labor_cents": 0, "days": 2, "warranty_days": 90, "valid_until": "2099-03-31"}
	}
	history := func(path string) (out []string) {
		got := x.ask(t, x.owner, path, map[string]any{}, 200, "")
		if err := x.schemas["EnterpriseF6WorkOrderList"].Value.VisitJSON(got); err != nil {
			t.Fatal("orders violate their contract", err)
		}
		quotes, _ := got["work_orders"].([]any)[0].(map[string]any)["quotes"].([]any)
		for _, raw := range quotes {
			q := raw.(map[string]any)
			at, known := q["recorded_at"]
			if known && !strings.HasPrefix(at.(string), "20") {
				t.Fatal("instant", at)
			}
			out = append(out, fmt.Sprintf("%v %v %v %v %v %v %v", q["revision"], q["selected"], q["supplier_id"] == shops[0], q["total_cents"], q["valid_until"], known, q["offer"] != nil))
		}
		return out
	}
	const orders = "/maintenance/work-orders/list"
	quote(2, map[string]any{"selected_quote_cents": 65000, "supplier_id": shops[1]})
	if got := history(orders); !slices.Equal(got, []string{"3 true false 65000 <nil> true false", "2 false true 70000 2099-01-31 false false"}) {
		t.Fatal("the quote of the earlier server was lost", got)
	}
	quote(3, map[string]any{"selected_quote_cents": 60000, "supplier_id": shops[0], "quote_valid_until": "2099-03-31",
		"comparison": map[string]any{"reason": "Synthetic price", "offers": []any{offer(shops[1], 61000), offer(shops[0], 60000)}}})
	want := []string{"4 false false 61000 2099-03-31 true true", "4 true true 60000 2099-03-31 true true", "3 false false 65000 <nil> true false", "2 false true 70000 2099-01-31 false false"}
	for _, path := range []string{orders, "/maintenance/work-orders/review/list"} {
		if got := history(path); !slices.Equal(got, want) {
			t.Fatal(path, got)
		}
	}
	if got := x.ask(t, x.owner, "/maintenance/requests/mine", map[string]any{}, 200, "")["requests"].([]any)[0].(map[string]any); got["id"] != order || got["quotes"] != nil {
		t.Fatal("the own requests show the other proposals", got)
	}
	if err := supplierAdminExec(t, x.f.Admin, x.org, `UPDATE org_work_order_quotes SET total_cents=1 WHERE org_id=$1`, x.org); err == nil {
		t.Fatal("a stored quote changed")
	}
}

// BR-MAINT-021, BR-MAINT-033: the person who decides reads the proposals that
// were compared, also when the vehicle is handed over or returned in between.
func TestAHoldKeepsTheComparisonOfTheQuote(t *testing.T) {
	x := payableHTTP(t)
	var offers []any
	for _, name := range []string{"A", "B"} {
		shop := onboardingID(t)
		x.ask(t, x.owner, "/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": shop, "kinds": []string{"WORKSHOP"}, "name": "Synthetic workshop " + name}, 201, "")
		offers = append(offers, map[string]any{"supplier_id": shop, "parts": "Synthetic pads", "parts_cents": 60000, "service": "", "labor_cents": 0, "days": 2, "warranty_days": 90, "valid_until": "2099-03-31"})
	}
	shop := offers[1].(map[string]any)["supplier_id"]
	order := x.ask(t, x.owner, "/maintenance/work-orders/save", advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic repair"}), 200, "")["result"].(map[string]any)["work_order_id"].(string)
	shown := func(step string, who matrixPerson, path, state string) {
		t.Helper()
		got := x.ask(t, who, path, map[string]any{}, 200, "")["work_orders"].([]any)[0].(map[string]any)
		comparison, _ := got["comparison"].(map[string]any)
		offered, _ := comparison["offers"].([]any)
		if got["state"] != state || comparison["reason"] != "Synthetic warranty" || comparison["selected"] != shop || len(offered) != 2 || comparison["revision"] != float64(2) {
			t.Fatal(step, path, got["state"], got["comparison"])
		}
	}
	const orders, reviews = "/maintenance/work-orders/list", "/maintenance/work-orders/review/list"
	x.step(t, order, 1, "QUOTE", map[string]any{"selected_quote_cents": 60000, "supplier_id": shop, "quote_valid_until": "2099-03-31", "comparison": map[string]any{"reason": "Synthetic warranty", "offers": offers}}, 200, "")
	shown("quoted", x.finance, reviews, "QUOTED")
	shown("quoted", x.owner, orders, "QUOTED")
	x.step(t, order, 2, "START_HOLD", nil, 200, "")
	shown("handed over", x.finance, reviews, "QUOTED")
	shown("handed over", x.owner, orders, "QUOTED")
	x.step(t, order, 3, "RELEASE_HOLD", map[string]any{"missing_reading_reason": "Synthetic display off"}, 200, "")
	shown("returned", x.finance, reviews, "QUOTED")
	shown("returned", x.owner, orders, "QUOTED")
	x.ask(t, x.finance, "/maintenance/work-orders/review/decide", advanceCommand(t, 4, map[string]any{"work_order_id": order, "decision": "APPROVE", "approved_cents": 60000, "reason": "Synthetic approval"}), 200, "")
	x.step(t, order, 5, "START_HOLD", nil, 200, "")
	shown("approved and handed over", x.owner, orders, "APPROVED")
}
