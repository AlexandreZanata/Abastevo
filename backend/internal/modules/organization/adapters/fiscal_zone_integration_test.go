//go:build integration

package adapters_test

import "testing"

// B-BR-FIS-010. The company moves between the two ends of the calendar, 25
// hours apart, so the local day differs at any hour that the test runs. What
// was posted before the change keeps its day, its zone and its month.
func TestFiscalZoneChangeMovesNothing(t *testing.T) {
	const east, west = "Pacific/Kiritimati", "Pacific/Pago_Pago"
	x := expenseSplitFixture(t)
	move := func(zone string) {
		t.Helper()
		settings := x.call(t, x.owner, "/settings/read", fiscalBody{}, 200, "", "")
		values := settings["values"].(fiscalBody)
		values["time_zone"] = zone
		x.call(t, x.owner, "/settings/change", fiscalBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": settings["revision"], "values": values, "reason": "Synthetic move"}, 200, "", "")
	}
	rows := func() (text string) {
		t.Helper()
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_object(
			'entries',(SELECT jsonb_agg(to_jsonb(e) ORDER BY e.operation_id) FROM org_fiscal_entries e WHERE e.org_id=$1),
			'drafts',(SELECT jsonb_agg(to_jsonb(d) ORDER BY d.operation_id) FROM org_fiscal_drafts d WHERE d.org_id=$1),
			'cash',(SELECT jsonb_agg(to_jsonb(c) ORDER BY c.operation_id) FROM org_fiscal_cash c WHERE c.org_id=$1))::text`, x.scope.OrgID().String()).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	posted := func(table, id string) (day, zone string) {
		t.Helper()
		if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(reporting_day,'YYYY-MM-DD'),reporting_zone FROM "+table+" WHERE operation_id=$1", id).Scan(&day, &zone); err != nil {
			t.Fatal(err)
		}
		return day, zone
	}
	stock := func() []any {
		return x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", fiscalBody{"sku": "ZONE-1", "revision": x.fiscalStock(t, "ZONE-1")["revision"]}, 200, "", ""))["movements"].([]any)
	}

	move(east)
	month, _ := x.fiscalMonth(t)
	x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": "ZONE-1", "unit": "UN", "quantity_milli": 10000, "amount_centavos": 3000})
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": "ZONE-1", "unit": "UN", "quantity_milli": 5000, "amount_centavos": 2500})
	draft := fiscalCommand(t, fiscalBody{"model": "55", "sale_id": sale})
	x.call(t, x.owner, "/fiscal/drafts/create", draft, 200, "", "")
	paid := fiscalCommand(t, fiscalBody{"kind": "SETTLE", "entry_id": sale, "revision": 1, "amount_centavos": 2500, "method": "PIX", "reference": "SYNTHETIC-1010"})
	x.call(t, x.finance, fiscalCashRecord, paid, 200, "", "")
	day, zone := posted("org_fiscal_entries", sale)
	for table, id := range map[string]string{"org_fiscal_drafts": draft["operation_id"].(string), "org_fiscal_cash": paid["operation_id"].(string)} {
		// The clock of the east may pass midnight between two commands, but never goes back.
		if d, z := posted(table, id); d < day || z != east || zone != east {
			t.Fatalf("%s was posted on %s in %s, the sale on %s in %s", table, d, z, day, zone)
		}
	}
	before, result, movements := rows(), x.fiscalResult(t, month), stock()
	wantFields(t, movements[0].(fiscalBody), fiscalBody{"operation_id": sale, "reporting_day": day})
	wantFields(t, result, fiscalBody{"revenue_centavos": "2500", "cost_centavos": "1500", "open_drafts": 1.0})

	move(west)
	_, today := x.fiscalMonth(t)
	if today >= day {
		t.Fatalf("the west is still on %s and the sale was on %s", today, day)
	}
	if after := rows(); after != before {
		t.Fatalf("the change of zone rewrote a posting:\n%s\n%s", before, after)
	}
	wantFields(t, x.fiscalResult(t, month), fiscalBody{"revenue_centavos": "2500", "cost_centavos": "1500", "open_drafts": 1.0, "entries": result["entries"]})
	wantFields(t, stock()[0].(fiscalBody), fiscalBody{"operation_id": sale, "reporting_day": day})
	flow := x.valid(t, "EnterpriseFiscalCashMovements", x.call(t, x.finance, "/fiscal/cash/movements", fiscalBody{"month": month}, 200, "", ""))
	wantFields(t, flow["items"].([]any)[0].(fiscalBody), fiscalBody{"origin_day": day})

	// A correction has the date and the zone of its own posting.
	back := x.fiscalEntry(t, fiscalBody{"kind": "RETURN", "original_id": sale})
	if d, z := posted("org_fiscal_entries", back); d >= day || z != west {
		t.Fatalf("the return was posted on %s in %s, the sale on %s", d, z, day)
	}
	if d, z := posted("org_fiscal_entries", sale); d != day || z != east {
		t.Fatalf("the return moved the sale to %s in %s", d, z)
	}
}
