//go:build integration

package adapters_test

import (
	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"testing"
)

// IND-016. The examples are bounded independently of the indication. Changing
// the reference never combines two sources or reuses a previous fueling revision.
func TestPriceDifferenceUsesOneSourceAndOnlyTheApprovedRevision(t *testing.T) {
	x := payableHTTP(t)
	a := x.amends
	id, _ := a.buy(t, "80000", "51920", "184190000", nil)
	other, _ := a.buy(t, "50000", "32450", "184490000", nil)
	add := func(fueling, source string, quantity, paid, diff int) {
		plantRow(t, x.f, `INSERT INTO org_price_comparisons(org_id,id,fueling_id,reference_source,status,product,unit,price_condition,coverage_stations,quantity_milli,paid_cents,effective_unit_price_milli,reference_unit_price_milli,reference_cents,difference_cents,difference_per_unit_milli)
 VALUES($1,$2,$3,$4,'COMPUTED','DIESEL_S10','L','STANDARD',12,$5,$6,6490,5990,$6::bigint-$7::bigint,$7,500)`, x.org, onboardingID(t), fueling, source, quantity, paid, diff)
	}
	add(id, "OFFICIAL", 80000, 51920, 4000)
	add(other, "OFFICIAL", 50000, 32450, -900)
	for i := 0; i < 52; i++ {
		add(id, "COMMUNITY", 80000, 51920, 1600)
	}
	check := func(scope map[string]any, value string, n, excluded int) {
		t.Helper()
		k := a.kpis(t, scope)["IND-016"]
		if k["display_value"] != value || k["approved_count"] != float64(n) || k["excluded_count"] != float64(excluded) {
			t.Errorf("scope %v: got %v, want %s for %d and %d excluded", scope, k, value, n, excluded)
		}
	}
	org := map[string]any{"dimension": "ORG"}
	check(org, "3100", 2, 0)
	check(map[string]any{"dimension": "UNIT", "dimension_id": x.unit}, "3100", 2, 0)
	check(map[string]any{"dimension": "ASSET", "dimension_id": x.vehicle.AssetID}, "3100", 2, 0)
	price := a.kpis(t, org)["IND-016"]
	if price["positive_centavos"] != "4000" || price["negative_centavos"] != "-900" || price["reference_source"] != "OFFICIAL" {
		t.Errorf("signed parts and source: %v", price)
	}
	// Test the restricted query directly. The current built-in dashboard
	// roles also have fueling read access, but a scoped delegation may not.
	if err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		summary, err := intelligence.New(tx).PriceDifference(t.Context(), intelligence.PriceDifferenceParams{OrgID: x.org, ShowExamples: false})
		if err != nil {
			return err
		}
		if string(summary.Examples) != "[]" || summary.Net != 3100 || summary.ComparedCount != 2 {
			t.Errorf("restricted overview has %d detail bytes and net %d for %d rows", len(summary.Examples), summary.Net, summary.ComparedCount)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Legacy duplicates of the same source and revision count only once,
	// including in the examples the reviewer sees.
	add(id, "OFFICIAL", 80000, 51920, 4000)
	examples := x.ask(t, x.owner, "/intelligence/kpis/overview", org, 200, "")["overview"].(map[string]any)["price_comparisons"].([]any)
	if len(examples) != 2 {
		t.Errorf("got %d examples of two fuelings", len(examples))
	}
	check(org, "3100", 2, 0)
	none := a.kpis(t, map[string]any{"dimension": "ORG", "period_end": "2000-01-01"})["IND-016"]
	if none["status"] != "INSUFFICIENT_DATA" || none["insufficiency_reason"] != "NO_REFERENCE" || none["display_value"] != nil {
		t.Errorf("empty scope %v", none)
	}
	a.decide(t, id, "APPROVE", 3, a.propose(t, id, 3, "80001", "51920", "PARTIAL", 200, ""), nil, 200, "")
	check(org, "-900", 1, 1)
	plantRow(t, x.f, `INSERT INTO org_finding_settings(org_id, reference_source) VALUES ($1,'COMMUNITY') ON CONFLICT(org_id) DO UPDATE SET reference_source='COMMUNITY'`, x.org)
	add(other, "COMMUNITY", 50000, 32450, 1000)
	check(org, "1000", 1, 1)
	answer := x.ask(t, x.owner, "/intelligence/kpis/overview", org, 200, "")["overview"].(map[string]any)
	sameLines(t, "only active comparisons", lines(answer, "price_comparisons", "reference_source", "fueling_id"), "COMMUNITY "+other)
}
