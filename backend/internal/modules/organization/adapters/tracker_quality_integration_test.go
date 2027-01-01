//go:build integration

package adapters_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
)

func TestTrackerQualityComparesTwoVehiclesExcludingPausesAndClosure(t *testing.T) {
	x, _, connection, _, _ := activeTelematics(t)
	ctx, org, asset := t.Context(), x.scope.OrgID().String(), x.vehicle.AssetID
	x.inForce(t)
	session := onboardingID(t)
	x.startTracking(t, x.syncFixtureState, session, 0, "PRECISE", 2)
	router := trackRouter(t, x)
	owner := trackLogin(t, x.person, router)
	base := "/v1/orgs/" + org + "/integrations/trackers/"
	other := (missionState{tripState: x.tripState}).otherVehicle(t, "").AssetID
	save := func(id, provider string) string {
		t.Helper()
		op := onboardingID(t)
		matrixCall(t, x.deviceFixtureState, router, owner, base+"save", map[string]any{"schema_version": 1, "operation_id": op, "asset_id": id, "label": "Synthetic receiver", "provider": provider, "device_code": "T-100", "expected_seconds": 3}, 200, "", "", nil)
		return op
	}
	device := save(asset, "synthetic-provider")
	save(other, "untested-provider")
	start := x.declaredNow(t).Truncate(time.Microsecond)
	// Use the actual receipt clock for the entire window. The third slot
	// starts six seconds after the first.
	x.tripAt = start
	request := map[string]any{"starts_at": start, "ends_at": start.Add(time.Hour), "asset_ids": []string{asset, other}}
	query := func() []any {
		t.Helper()
		got := matrixCall(t, x.deviceFixtureState, router, owner, base+"quality", request, 200, "", "", nil)
		raw, err := json.Marshal(got)
		if err != nil || strings.Contains(string(raw), x.trip) || strings.Contains(string(raw), connection) || strings.Contains(string(raw), "observed_at") || strings.Contains(string(raw), "lat_e7") {
			t.Fatal("private evidence leaked")
		}
		return got["items"].([]any)
	}
	if rows := query(); len(rows) != 2 || rows[1].(map[string]any)["sufficient"] != false || rows[1].(map[string]any)["coverage_permille"] != nil {
		t.Fatal(rows)
	}
	manager := matrixNewPerson(t, x.deviceFixtureState, router)
	matrixAssign(t, x.deviceFixtureState, manager, "FLEET_MANAGER", "ORG", "ACTIVE")
	matrixCall(t, x.deviceFixtureState, router, manager, base+"quality", request, 403, "FORBIDDEN", "integ.connection.manage", nil)
	matrixCall(t, x.deviceFixtureState, router, owner, "/v1/orgs/"+x.f.Organizations[1].ID+"/integrations/trackers/quality", request, 404, "NOT_FOUND", "", nil)
	request["asset_ids"] = []string{asset, asset}
	matrixCall(t, x.deviceFixtureState, router, owner, base+"quality", request, 400, "MALFORMED", "", nil)
	request["asset_ids"] = []string{asset, other}
	request["ends_at"] = start.Add(8 * 24 * time.Hour)
	matrixCall(t, x.deviceFixtureState, router, owner, base+"quality", request, 400, "MALFORMED", "", nil)
	request["ends_at"] = start.Add(time.Hour)
	x.lifecycle(t, x.syncFixtureState, tripapp.PauseOperationType, 1, 6)
	x.lifecycle(t, x.syncFixtureState, tripapp.ResumeOperationType, 2, 7)
	x.lifecycle(t, x.syncFixtureState, tripapp.CancelOperationType, 3, 8)
	// Raw receipts model two identical accepted bursts. Neither repeats
	// nor two observations in the same slot improve coverage.
	for i := 0; i < 2; i++ {
		if _, err := x.f.Admin.Exec(ctx, `INSERT INTO org_telematics_evidence
 (org_id,connection_id,batch_id,trip_id,tracking_session_id,provider_code,payload_hash,precise,approximate,insufficient,received_at,tracker_id,observed_at)
 VALUES ($1,$2,$3,$4,$5,'synthetic-provider',repeat('b',64),3,0,0,$6,$7,$8)`,
			org, connection, onboardingID(t), x.trip, session, start.Add(6200*time.Millisecond), device, []time.Time{start.Add(time.Millisecond), start.Add(2 * time.Millisecond), start.Add(6 * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	// Validate the complete interval against the same wall clock the read uses.
	if delta := start.Add(8100 * time.Millisecond).Sub(x.declaredNow(t)); delta > 0 {
		time.Sleep(delta)
	}
	rows := query()
	item := rows[0].(map[string]any)
	if item["expected"] != 4.0 || item["received"] != 2.0 || item["samples"] != 3.0 || item["missing"] != 2.0 || item["coverage_permille"] != 500.0 || item["peak_delay_ms"] != 6199.0 || item["mean_delay_ms"] != 4199.0 {
		t.Fatal(rows)
	}
}
