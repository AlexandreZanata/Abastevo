//go:build integration

package adapters_test

import (
	"reflect"
	"testing"
)

// BR-ORG-039: the company chooses how its consumption is written. Every member
// learns the choice with the company, and no stored value and no other answer
// changes with it.
func TestConsumptionDisplayIsOnlyAnnounced(t *testing.T) {
	h := fuelingHistoryFixture(t)
	truck, _ := h.metered(t, "ab-7")
	for _, v := range [][3]string{{"80000", "51920", "20100000"}, {"60000", "38940", "20600000"}} {
		h.buy(t, v[0], v[1], v[2], func(p map[string]any) {
			p["asset_id"] = truck.AssetID
			p["reading"].(map[string]any)["meter_id"], p["reading"].(map[string]any)["segment_id"] = truck.MeterID, truck.SegmentID
		})
	}
	const stored = `SELECT string_agg(to_jsonb(f)::text,'' ORDER BY id)||(SELECT string_agg(to_jsonb(r)::text,'' ORDER BY id) FROM org_meter_readings r WHERE r.org_id=$1) FROM org_fuelings f WHERE f.org_id=$1`
	facts := func() (rows string, answers []any) {
		t.Helper()
		if err := h.f.Admin.QueryRow(t.Context(), stored, h.org).Scan(&rows); err != nil || rows == "" {
			t.Fatal("stored facts", err)
		}
		answers = append(answers, h.post(t, h.owner, "/intelligence/consumption/read", map[string]any{"asset_id": truck.AssetID}, 200, "")["consumption"],
			h.kpis(t, map[string]any{"dimension": "ASSET", "dimension_id": truck.AssetID})["IND-003"])
		return rows, answers
	}
	driver := matrixNewPerson(t, h.deviceFixtureState, h.router)
	matrixAssign(t, h.deviceFixtureState, driver, "DRIVER", "SELF", "ACTIVE")
	announced := func(want string) {
		t.Helper()
		for who, p := range map[string]matrixPerson{"owner": h.owner, "driver": driver} {
			view := matrixCall(t, h.deviceFixtureState, h.router, p, "/v1/org-access/contexts/read", map[string]any{"organization_id": h.org, "membership_id": p.member}, 200, "", "", nil)
			if view["consumption_display"] != want {
				t.Error(who, "reads the unit", view["consumption_display"], "want", want)
			}
		}
	}

	announced("KM_PER_L")
	rows, answers := facts()
	span := answers[0].(map[string]any)["spans"].([]any)[0].(map[string]any)
	if span["usage"] != 500000.0 || span["quantity_milli"] != 60000.0 {
		t.Fatal("the interval", span)
	}
	settings := h.post(t, h.owner, "/settings/read", map[string]any{}, 200, "")
	values := settings["values"].(map[string]any)
	values["consumption_display"] = "L_PER_100KM"
	h.post(t, h.owner, "/settings/change", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": settings["revision"], "values": values, "reason": "Synthetic choice"}, 200, "")
	announced("L_PER_100KM")
	if after, now := facts(); after != rows || !reflect.DeepEqual(now, answers) {
		t.Fatal("the choice changed a stored value or an answer", now)
	}
}
