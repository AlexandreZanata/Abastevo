//go:build integration

package adapters_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFleetCoverageGroupedReachGapsAndHiddenAssets(t *testing.T) {
	x := trackingFixture(t)
	m := missionState{tripState: x.tripState}
	org := x.scope.OrgID().String()
	router := trackRouter(t, x)
	owner := trackLogin(t, x.person, router)
	path := "/v1/orgs/" + org + "/fleet/assets/"
	ids := []string{x.vehicle.AssetID}
	for range 9 {
		ids = append(ids, m.otherVehicle(t, "").AssetID)
	}
	start := x.declaredNow(t).Truncate(time.Millisecond)
	request := map[string]any{"asset_ids": ids, "starts_at": start, "ends_at": start.Add(8 * time.Hour)}
	check := func(actor matrixPerson, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, x.deviceFixtureState, router, actor, path+"coverage", request, status, code, "", nil)
	}
	old := time.Now()
	for _, id := range ids {
		matrixCall(t, x.deviceFixtureState, router, owner, path+id+"/assignments/list", map[string]any{"limit": 20}, 200, "", "", nil)
	}
	baseline := time.Since(old)
	now := time.Now()
	got := check(owner, 200, "")
	t.Logf("ten vehicles: ten sequential requests %s, grouped %s", baseline, time.Since(now))
	items := got["items"].([]any)
	raw, err := json.Marshal(got)
	if err != nil || strings.Contains(string(raw), "employee_id") || strings.Contains(string(raw), "assignment_id") || len(items) != 10 || got["partial"] != true {
		t.Fatal("invalid grouped response", err)
	}
	for i, v := range items {
		row := v.(map[string]any)
		window := row["window"].(map[string]any)
		gaps := window["gaps"].([]any)
		if row["asset_id"] != ids[i] || i == 0 && len(gaps) > 0 || i > 0 && len(gaps) != 1 {
			t.Fatal(i, row)
		}
	}
	manager := matrixNewPerson(t, x.deviceFixtureState, router)
	m.scopedGrant(t, manager.member, "FLEET_MANAGER", "ASSET", ids[1])
	scoped := check(manager, 200, "")
	for i, v := range scoped["items"].([]any) {
		if (v.(map[string]any)["window"] != nil) != (i == 1) {
			t.Fatal("outside asset reach", i)
		}
	}
	request["asset_ids"] = []string{onboardingID(t)}
	if check(owner, 200, "")["items"].([]any)[0].(map[string]any)["window"] != nil {
		t.Fatal("unknown asset reported as uncovered")
	}
	request["asset_ids"] = append(ids, ids[0])
	check(owner, 400, "MALFORMED")
	request["asset_ids"] = []string{ids[0], ids[0]}
	check(owner, 400, "MALFORMED")
	request["asset_ids"] = ids[:1]
	if check(owner, 200, "")["partial"] != false {
		t.Fatal("complete coverage marked partial")
	}
	matrixCall(t, x.deviceFixtureState, router, owner, "/v1/orgs/"+x.f.Organizations[1].ID+"/fleet/assets/coverage", request, 404, "NOT_FOUND", "", nil)
}
