//go:build integration

package adapters_test

import (
	"testing"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
)

// BR-FUEL-004: an additive keeps its quantity and its cost, and no fuel figure
// reads it: it neither closes nor enters an interval, and it is not fuel volume.
func TestAdditiveIsNeverFuel(t *testing.T) {
	h := fuelingHistoryFixture(t)
	additive, err := fleet.NewTank(fuel.Catalog{}, fleet.Additive, "30000", []string{"ARLA_32"})
	if err != nil {
		t.Fatal(err)
	}
	truck, _ := h.metered(t, "ab-7", additive)
	buy := func(product, quantity, paid, reading string) string {
		t.Helper()
		id, _ := h.buy(t, quantity, paid, reading, func(p map[string]any) {
			p["asset_id"], p["product"] = truck.AssetID, product
			p["reading"].(map[string]any)["meter_id"], p["reading"].(map[string]any)["segment_id"] = truck.MeterID, truck.SegmentID
		})
		return id
	}
	// Each additive is a full tank with a valid reading between two of diesel.
	buy("DIESEL_S10", "80000", "51920", "20100000")
	bought := buy("ARLA_32", "20000", "12980", "20400000")
	buy("DIESEL_S10", "60000", "38940", "20600000")
	h.imported(t, h.owner,
		historyLine(1, "ab-7", h.ago(100), "100000", "64900", "18000"),
		with(historyLine(2, "ab-7", h.ago(95), "15000", "7000", "18200"), map[string]any{"product": "ARLA_32"}),
		historyLine(3, "ab-7", h.ago(90), "90000", "58410", "18500"))

	view := h.post(t, h.owner, "/intelligence/consumption/read", map[string]any{"asset_id": truck.AssetID}, 200, "")["consumption"].(map[string]any)
	spans := map[bool][]map[string]any{}
	for _, entry := range view["spans"].([]any) {
		span := entry.(map[string]any)
		if span["product"] != "DIESEL_S10" || span["reason"] == "MIXED_PRODUCTS" {
			t.Error("an additive took part in an interval", span)
		}
		// From the last imported fueling to the first recorded one there is no figure.
		if imported, _ := span["imported"].(bool); span["reason"] != "IMPORTED_MIX" {
			spans[imported] = append(spans[imported], span)
		}
	}
	for imported, want := range map[bool][3]float64{false: {500000, 60000, 38940}, true: {500000, 90000, 58410}} {
		got := spans[imported]
		if len(got) != 1 || got[0]["reason"] != nil || got[0]["fuelings"] != 1.0 ||
			got[0]["usage"] != want[0] || got[0]["quantity_milli"] != want[1] || got[0]["cost_centavos"] != want[2] {
			t.Errorf("imported=%t: %v", imported, got)
		}
	}
	kpis := h.kpis(t, map[string]any{"dimension": "ASSET", "dimension_id": truck.AssetID})
	if volume := kpis["IND-002"]; volume["status"] != "COMPUTED" || volume["display_value"] != "140000" {
		t.Error("fuel volume", volume)
	}
	if ratio := kpis["IND-003"]; ratio["status"] != "COMPUTED" || ratio["display_value"] != "8.33" {
		t.Error("consumption", ratio)
	}
	if total := kpis["IND-008"]; total["display_value"] != "103840" {
		t.Error("the additive lost its cost", total)
	}
	var quantity, paid, cost int64
	if err := h.f.Admin.QueryRow(t.Context(), `SELECT f.quantity,f.paid_centavos,e.paid_centavos FROM org_fuelings f JOIN org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
		WHERE f.org_id=$1 AND f.id=$2 AND f.product='ARLA_32'`, h.org, bought).Scan(&quantity, &paid, &cost); err != nil || quantity != 20000 || paid != 12980 || cost != 12980 {
		t.Error("the additive is not recorded", quantity, paid, cost, err)
	}
}
