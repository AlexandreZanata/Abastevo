package apicontract

import (
	"encoding/json"
	"maps"
	"testing"
)

// EMP-TRIP-006: the trip list and the read of one trip bind trip.trip.read on
// the actual router with closed shapes that cannot carry a place, a typed text
// of the logbook or an amount (B-BR-EMP-703..706).
func TestTripRecordsContractShapesAndGuards(t *testing.T) {
	doc := loadSpec(t)
	examples := map[string]map[string]any{}
	for _, name := range []string{"EnterpriseTripListRequest", "EnterpriseTripItem", "EnterpriseTripPage", "EnterpriseTripReading", "EnterpriseTripTimelineFact", "EnterpriseTripHandoverFact", "EnterpriseTripView", "EnterpriseExpenseReviewQueueRequest"} {
		schema := doc.Components.Schemas[name]
		if schema == nil || schema.Value == nil || schema.Value.Example == nil {
			t.Fatal("missing trip record schema or explicit example", name)
		}
		var example map[string]any
		if json.Unmarshal(mustJSON(t, schema.Value.Example), &example) != nil || schema.Value.VisitJSON(example) != nil {
			t.Fatal("invalid trip record example", name)
		}
		examples[name] = example
	}
	with := func(name, key string, value any) error {
		v := maps.Clone(examples[name])
		v[key] = value
		return doc.Components.Schemas[name].Value.VisitJSON(v)
	}
	for _, name := range []string{"EnterpriseTripItem", "EnterpriseTripTimelineFact", "EnterpriseTripView"} {
		for _, private := range []string{"latitude", "longitude", "coordinates", "place", "text", "note", "description", "run_clock", "company_centavos", "fuelings", "expenses"} {
			if with(name, private, "private") == nil {
				t.Error("private trip data admitted", name, private)
			}
		}
	}
	// The operational and the review state are separate vocabularies.
	for key, bad := range map[string]string{"operational_state": "APPROVED", "review_state": "COMPLETED"} {
		if with("EnterpriseTripItem", key, bad) == nil || with("EnterpriseTripListRequest", key, bad) == nil || with("EnterpriseTripView", key, bad) == nil {
			t.Error("mixed states", key)
		}
	}
	for key, bad := range map[string]any{"limit": 101.0, "operational_state": "PLANNED", "unit_id": "7b0e2a54-0000-4000-8000-000000008302"} {
		if with("EnterpriseTripListRequest", key, bad) == nil {
			t.Error("invalid list request admitted", key)
		}
	}
	for _, state := range []string{"SUBMITTED", "IN_REVIEW", "RETURNED", "APPROVED", "REJECTED"} {
		if with("EnterpriseExpenseReviewQueueRequest", "state", state) != nil {
			t.Error("expense state refused", state)
		}
	}
	if with("EnterpriseExpenseReviewQueueRequest", "state", "CANCELLED") == nil || with("EnterpriseExpenseReviewQueueRequest", "trip_id", "x") == nil {
		t.Error("invalid expense filter admitted")
	}

	want := map[string]any{"permission": "trip.trip.read", "write": false, "fresh": false, "require_revision": false, "company_only": true, "success": 200.0}
	for _, path := range []string{"/v1/orgs/{org_id}/trips/list", "/v1/orgs/{org_id}/trips/{trip_id}/read"} {
		item := doc.Paths.Value(path)
		if item == nil || item.Post == nil {
			t.Fatal("missing trip read", path)
		}
		var got map[string]any
		if json.Unmarshal(mustJSON(t, item.Post.Extensions["x-abastevo-organization"]), &got) != nil || !maps.Equal(got, want) {
			t.Error("guard metadata drift", path, got)
		}
		document, router := companyRoutes(t)
		if err := ValidateOrganizationRoutes(router, document); err != nil {
			t.Fatal(err)
		}
		drift := maps.Clone(want)
		drift["permission"] = "trip.trip.review"
		document.Paths.Value(path).Post.Extensions["x-abastevo-organization"] = drift
		if ValidateOrganizationRoutes(router, document) == nil {
			t.Error("another permission accepted", path)
		}
	}
}
