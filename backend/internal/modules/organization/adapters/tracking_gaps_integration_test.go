//go:build integration

package adapters_test

import (
	"testing"
	"time"

	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
)

func TestTrackingStationaryLimitStaysWithPolicyVersion(t *testing.T) {
	x := trackingFixture(t)
	router := trackingPolicyRouter(t, x)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	base := "/v1/orgs/" + org + "/tracking/policy/"
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	driver := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")
	inForce := lifecycleDBNow(t, x.legalFixtureState).Add(-time.Hour).Format(time.RFC3339Nano)
	cmd := policyBody(onboardingID(t), nil, "EXPECTED", "notice-2026.11", inForce)
	cmd["stationary_hours"] = 13
	matrixCall(t, fx, router, owner, base+"change", cmd, 400, "MALFORMED", "", nil)
	cmd["stationary_hours"] = 1
	matrixCall(t, fx, router, driver, base+"change", cmd, 403, "FORBIDDEN", "org.settings.manage", nil)
	matrixCall(t, fx, router, owner, base+"change", cmd, 200, "", "", nil)
	again := matrixCall(t, fx, router, owner, base+"change", cmd, 200, "", "", nil)
	if again["replayed"] != true {
		t.Fatal("change did not replay")
	}
	cmd["stationary_hours"] = 0
	matrixCall(t, fx, router, owner, base+"change", cmd, 409, "OPERATION_ID_REUSED", "", nil)
	for _, h := range []int{1, 0, 12} {
		if h != 1 {
			rev := 1
			if h == 12 {
				rev = 2
			}
			cmd = policyBody(onboardingID(t), rev, "EXPECTED", "notice-2026.11", inForce)
			cmd["stationary_hours"] = h
			matrixCall(t, fx, router, owner, base+"change", cmd, 200, "", "", nil)
		}
		for _, call := range []struct {
			who  matrixPerson
			path string
		}{{owner, "read"}, {driver, "mine"}} {
			got := matrixCall(t, fx, router, call.who, base+call.path, map[string]any{}, 200, "", "", nil)
			if got["stationary_hours"] != float64(h) {
				t.Fatal("missing stationary policy", h, got)
			}
		}
	}
	// Old policy editors must not reset a non-default limit.
	legacy := policyBody(onboardingID(t), 3, "OPTIONAL", "notice-2026.11", inForce)
	matrixCall(t, fx, router, owner, base+"change", legacy, 200, "", "", nil)
	if got := matrixCall(t, fx, router, owner, base+"read", map[string]any{}, 200, "", "", nil); got["stationary_hours"] != float64(12) {
		t.Fatal("legacy request lost limit")
	}
}

func TestTrackingExpectedTripShowsTheReasonOnlyUnderLivePermission(t *testing.T) {
	x := trackingFixture(t)
	router := trackRouter(t, x)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	path := "/v1/orgs/" + org + "/tracking/live/list"
	supervisor := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, supervisor, "SUPERVISOR", "ORG", "ACTIVE")
	auditor := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	query := map[string]any{"without_tracking": true, "page_after": "", "limit": 10, "skip_alerts": true}
	matrixCall(t, fx, router, auditor, path, query, 403, "FORBIDDEN", "gps.location.read_live", nil)
	read := func() []any {
		t.Helper()
		v := matrixCall(t, fx, router, supervisor, path, query, 200, "", "", nil)
		return v["items"].([]any)
	}
	if len(read()) != 0 {
		t.Fatal("OFF trip reported")
	}
	x.inForce(t)
	if len(read()) != 0 {
		t.Fatal("a later change applied retroactively")
	}
	session := onboardingID(t)
	x.startTracking(t, x.syncFixtureState, session, 1, "NONE", 2)
	entries := read()
	if len(entries) != 1 {
		t.Fatalf("missing permission refusal, got %d trips", len(entries))
	}
	row := entries[0].(map[string]any)
	if row["trip_id"] != x.trip || row["reason"] != "PERMISSION_DENIED" || len(row) != 4 {
		t.Fatal("unexpected trip status", row)
	}
	x.startTracking(t, x.syncFixtureState, session, 5, "PRECISE", 3)
	if len(read()) != 0 {
		t.Fatal("recording trip still reported")
	}
	other := x.otherTrip(t, x.driver(t))
	entries = read()
	if len(entries) != 1 {
		t.Fatal("expected trip without an attempt missing")
	}
	row = entries[0].(map[string]any)
	if row["trip_id"] != other || row["reason"] != "NOT_STARTED" || len(row) != 4 {
		t.Fatal("invented trip status", row)
	}
	var count int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events
 WHERE org_id=$1 AND actor_id=$2 AND target_type='trip' AND target_id=$3 AND action='location.live.accessed'`, org, supervisor.account, other).Scan(&count); err != nil || count != 1 {
		t.Fatal("missing live access audit", count, err)
	}
	query["page_after"] = other
	if len(read()) != 0 {
		t.Fatal("cursor repeated a trip")
	}
	query["page_after"] = ""
	// The phone's stationary guard leaves the trip in progress. A later policy
	// change does not affect either the session or the already-received trip.
	x.policy(t, "OFF", nil)
	op := x.eventOp(t, x.syncFixtureState, trackingapp.SuspendOperationType, session, x.at(8), "LONG_STATIONARY")
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 4, trackingCounts{transitions: 1})
	query["limit"] = 1
	first := matrixCall(t, fx, router, supervisor, path, query, 200, "", "", nil)
	page := first["items"].([]any)
	if len(page) != 1 || first["next_trip_id"] != page[0].(map[string]any)["trip_id"] {
		t.Fatal("missing cursor")
	}
	query["page_after"] = first["next_trip_id"]
	page = append(page, read()...)
	if len(page) != 2 {
		t.Fatal("stable roster pagination")
	}
	reasons := map[any]any{}
	for _, item := range page {
		m := item.(map[string]any)
		reasons[m["trip_id"]] = m["reason"]
	}
	if reasons[x.trip] != "LONG_STATIONARY" || reasons[other] != "NOT_STARTED" {
		t.Fatal("incorrect reason after suspension")
	}
	driver := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")
	matrixCall(t, fx, router, driver, path, query, 403, "FORBIDDEN", "gps.location.read_live", nil)
	delete(query, "page_after")
	matrixCall(t, fx, router, supervisor, path, query, 400, "MALFORMED", "", nil)
}
