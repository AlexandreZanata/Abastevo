//go:build integration

package adapters_test

import (
	"testing"
)

// B-BR-EMP-730 on real PostGIS: a form names the active places of the company
// for who works on all of it, and for nobody else.
func TestSettingsPlacesNameTheActiveUnitsAndCostCentres(t *testing.T) {
	x := detectionFixture(t)
	fx, path := x.deviceFixtureState, x.base+"/settings/places/list"
	names := func(who matrixPerson, body map[string]any) (out []string, next string) {
		t.Helper()
		page := matrixCall(t, fx, x.router, who, path, body, 200, "", "", nil)
		for _, raw := range page["items"].([]any) {
			v := raw.(map[string]any)
			if len(v) != 3 || v["id"] == "" {
				t.Fatal("a place carries more or less than its name", v)
			}
			out = append(out, v["name"].(string))
		}
		return out, page["next_cursor"].(string)
	}
	create := func(kind, name, code string) string {
		t.Helper()
		out := x.post(t, "/"+kind+"/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "name": name, "code": code}, 201, "")
		if id, ok := out["unit_id"].(string); ok {
			return id
		}
		return out["cost_centre_id"].(string)
	}
	before, _ := names(x.owner, map[string]any{"kind": "UNIT"})
	create("units", "Synthetic north", "NO-1")
	closed := create("units", "Synthetic closed", "CL-1")
	centre := create("cost-centres", "Synthetic works", "WO-1")
	x.post(t, "/units/"+closed+"/archive", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "")
	for _, role := range []string{"FLEET_MANAGER", "SUPERVISOR", "FINANCE", "APPROVER"} {
		person := matrixNewPerson(t, fx, x.router)
		matrixAssign(t, fx, person, role, "ORG", "ACTIVE")
		units, _ := names(person, map[string]any{"kind": "UNIT"})
		centres, _ := names(person, map[string]any{"kind": "COST_CENTRE"})
		if len(units) != len(before)+1 || len(centres) < 1 {
			t.Errorf("%s: units %v, cost centres %v", role, units, centres)
		}
		matrixCall(t, fx, x.router, person, x.base+"/cost-centres/"+centre+"/read", map[string]any{}, 403, "FORBIDDEN", "org.structure.manage", nil)
	}
	for total, cursor := 0, ""; ; {
		body := map[string]any{"kind": "UNIT", "limit": 1}
		if cursor != "" {
			body["cursor"] = cursor
		}
		page, next := names(x.owner, body)
		total += len(page)
		if next == "" {
			if total != len(before)+1 {
				t.Error("pages lost or repeated a unit", total)
			}
			break
		}
		// A cursor belongs to its list.
		matrixCall(t, fx, x.router, x.owner, path, map[string]any{"kind": "COST_CENTRE", "limit": 1, "cursor": next}, 400, "MALFORMED", "", nil)
		cursor = next
	}
	for _, body := range []map[string]any{{}, {"kind": "TEAM"}, {"kind": "UNIT", "limit": 101}, {"kind": "UNIT", "cursor": "x"}, {"kind": "UNIT", "state": "ARCHIVED"}} {
		matrixCall(t, fx, x.router, x.owner, path, body, 400, "MALFORMED", "", nil)
	}
	driver, part, outside := matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")
	matrixAssign(t, fx, part, "SUPERVISOR", "UNIT", "ACTIVE")
	matrixAssign(t, fx, outside, "OWNER", "ORG", "NONE")
	for _, person := range []matrixPerson{driver, part, outside} {
		matrixCall(t, fx, x.router, person, path, map[string]any{"kind": "UNIT"}, 403, "FORBIDDEN", "org.settings.read", nil)
	}
	other := legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	matrixCall(t, fx, x.router, x.owner, "/v1/orgs/"+other.scope.OrgID().String()+"/settings/places/list", map[string]any{"kind": "UNIT"}, 404, "NOT_FOUND", "", nil)
}
