//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"slices"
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
