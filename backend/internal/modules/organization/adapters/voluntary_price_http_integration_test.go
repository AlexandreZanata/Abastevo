//go:build integration

package adapters_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// BR-PUB-001, B-BR-EMP-587: a company price is published only by its own
// command of the owner, and the record holds the station, the product, the
// unit, the price and its condition, nothing of the company's papers.
func TestCompanyPriceIsPublishedOnlyByItsOwnerAndHoldsNothingElse(t *testing.T) {
	x := payableHTTP(t)
	fueling, _ := x.fuel(t, "81240", "184200000", "PIX")
	count := func() string {
		t.Helper()
		return x.value(t, `SELECT concat_ws(' ',(SELECT count(*) FROM org_voluntary_price_publications WHERE org_id=$1),(SELECT count(*) FROM community_observations),(SELECT count(*) FROM station_announced_prices))`)
	}
	if got := count(); got != "0 0 0" {
		t.Fatal("an approved fueling published a price", got)
	}
	command := func() map[string]any {
		body := advanceCommand(t, 0, map[string]any{"fueling_id": fueling, "station_id": "synthetic-station", "product": "DIESEL_S10", "unit": "L", "unit_price_milli": 6490, "price_condition": "CASH",
			"reason": "Synthetic negotiated contract", "reference_code": "Synthetic paper 4512"})
		body["action"] = "VOLUNTARY_PRICE"
		return body
	}
	for _, role := range []string{"ADMIN", "FLEET_MANAGER", "SUPERVISOR", "FINANCE", "APPROVER", "AUDITOR", "DRIVER"} {
		person := matrixNewPerson(t, x.deviceFixtureState, x.router)
		if role != "DRIVER" {
			matrixAssign(t, x.deviceFixtureState, person, role, "ORG", "ACTIVE")
		}
		matrixCall(t, x.deviceFixtureState, x.router, person, x.base+"/consolidation/grants/save", command(), 403, "FORBIDDEN", "org.group.manage", nil)
	}
	if got := count(); got != "0 0 0" {
		t.Fatal("a refused person published a price", got)
	}

	result, _ := x.ask(t, x.owner, "/consolidation/grants/save", command(), 200, "")["result"].(map[string]any)
	if got := slices.Sorted(maps.Keys(result)); !slices.Equal(got, []string{"anonymized", "product", "publication_id", "station_id", "unit_price_milli"}) {
		t.Fatal("fields of the answer", got)
	}
	// Besides the record itself, only who published what, for the company.
	if got := x.value(t, `SELECT string_agg(k,' ' ORDER BY k) FROM org_voluntary_price_publications p, jsonb_object_keys(to_jsonb(p)) k WHERE p.org_id=$1`); got !=
		"fueling_id id operation_id org_id price_condition product published_at published_by_membership_id station_id unit unit_price_milli" {
		t.Fatal("fields of the record", got)
	}
	if got := x.value(t, `SELECT concat_ws(' ',station_id,product,unit,unit_price_milli,price_condition) FROM org_voluntary_price_publications WHERE org_id=$1 AND fueling_id=$2`, fueling); got != "synthetic-station DIESEL_S10 L 6490 CASH" {
		t.Fatal("record", got)
	}
	if got := x.value(t, `SELECT to_jsonb(p)::text FROM org_voluntary_price_publications p WHERE org_id=$1`); strings.Contains(got, "Synthetic") || strings.Contains(got, "4512") {
		t.Fatal("the record holds a paper of the company", got)
	}
	if got := count(); got != "1 0 0" {
		t.Fatal("the price left the company's own record", got)
	}
	// One fueling has one publication.
	x.ask(t, x.owner, "/consolidation/grants/save", command(), 409, "CONFLICT")
	if got := count(); got != "1 0 0" {
		t.Fatal("a fueling published twice", got)
	}
}
