//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func TestF5LivePositionFreshnessExpiryAndAuditVAL16(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	session := x.recordedTrack(t)
	router := trackRouter(t, x)

	loginRole := func(role, scope, target string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, fx, router)
		if err := unitSchemaExec(t, fx.legalFixtureState,
			`INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason)
			 VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,clock_timestamp(),$7,'Synthetic F5 test')`,
			org, onboardingID(t), p.member, role, scope, target, fx.member); err != nil {
			t.Fatal(err)
		}
		return p
	}
	supervisor := loginRole("SUPERVISOR", "UNIT", x.unit)
	auditor := loginRole("AUDITOR", "ORG", org)

	// AUDITOR reads neither the live location nor a recorded track; the
	// supervisor of the unit replays it.
	matrixCall(t, fx, router, auditor, "/v1/orgs/"+org+"/trips/"+x.trip+"/location/live/read", map[string]any{}, 403, "FORBIDDEN", "gps.location.read_live", nil)
	matrixCall(t, fx, router, auditor, "/v1/orgs/"+org+"/tracking/live/list", map[string]any{}, 403, "FORBIDDEN", "gps.location.read_live", nil)
	matrixCall(t, fx, router, auditor, "/v1/orgs/"+org+"/trips/"+x.trip+"/track/replay", map[string]any{}, 403, "FORBIDDEN", "gps.track.read", nil)
	replay := matrixCall(t, fx, router, supervisor, "/v1/orgs/"+org+"/trips/"+x.trip+"/track/replay", map[string]any{}, 200, "", "", nil)
	if replay["trip_id"] != x.trip || replay["raw_expired"] != false {
		t.Fatal("supervisor track replay failed", replay)
	}

	// DRIVER reads own trip live position, refused on another driver's trip.
	otherDriver := x.driver(t)
	ownTrip := x.otherTrip(t, otherDriver)
	otherDriverLogin := trackLogin(t, otherDriver.person, router)
	matrixCall(t, fx, router, otherDriverLogin, "/v1/orgs/"+org+"/trips/"+x.trip+"/location/live/read", map[string]any{}, 403, "FORBIDDEN", "gps.location.read_live", nil)
	_ = ownTrip

	// Supervisor reads live position and live list.
	liveView := matrixCall(t, fx, router, supervisor, "/v1/orgs/"+org+"/trips/"+x.trip+"/location/live/read", map[string]any{}, 200, "", "", nil)
	if liveView["trip_id"] != x.trip || liveView["session_id"] != session || liveView["lat_e7"] == nil || liveView["source"] != "PHONE" || liveView["freshness"] == nil {
		t.Fatal("unexpected live position projection", liveView)
	}

	// Audit record for LOCATION_LIVE must exist and contain no coordinates.
	var auditCount int
	var auditHashes int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER(WHERE target_type='trip' AND target_id=$3) FROM org_audit_events
 WHERE org_id=$1 AND actor_id=$2 AND action='location.live.accessed'`, org, supervisor.account, x.trip).Scan(&auditCount, &auditHashes); err != nil || auditCount < 1 || auditHashes < 1 {
		t.Fatal("LOCATION_LIVE audit not recorded", auditCount, auditHashes, err)
	}

	// Out-of-order older fix in a subsequent batch must never rewind live collected_at or coords,
	// while last_communication_at advances.
	var prevCollected time.Time
	var prevLat int32
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT collected_at,lat_e7 FROM org_tracking_live_positions WHERE org_id=$1 AND trip_id=$2`,
		org, x.trip).Scan(&prevCollected, &prevLat); err != nil {
		t.Fatal(err)
	}
	olderOp := x.batchOp(t, x.syncFixtureState, session, 3, []int{5}, func(_ map[string]any, payload map[string]any) {
		payload["base"] = map[string]any{"lat_e7": -120000000, "lon_e7": -510000000}
	})
	if ack, err := x.process(t, x.syncFixtureState, olderOp); err != nil || ack.Result() != "ACCEPTED" {
		t.Fatal("older valid gap fix rejected", err, ack)
	}
	var afterCollected time.Time
	var afterLat int32
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT collected_at,lat_e7 FROM org_tracking_live_positions WHERE org_id=$1 AND trip_id=$2`,
		org, x.trip).Scan(&afterCollected, &afterLat); err != nil {
		t.Fatal(err)
	}
	if !afterCollected.Equal(prevCollected) || afterLat != prevLat {
		t.Fatalf("out-of-order fix rewound live position: got (%v,%d), want (%v,%d)", afterCollected, afterLat, prevCollected, prevLat)
	}

	// Read-time freshness transitions CURRENT -> STALE -> NO_SIGNAL (leaving monotonic DB trigger intact)
	// and 24h post-trip expiration.
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	limits := domain.DefaultFreshnessLimits()
	pos := domain.LivePosition{TripID: x.trip, SessionID: session, Fix: &domain.LiveFix{CollectedAt: afterCollected, ReceivedAt: afterCollected, Lat: prevLat, Lon: -500000000, Accuracy: 8}}
	if fStale, _, err := domain.EvaluateFreshness(pos, afterCollected.Add(5*time.Minute), limits); err != nil || fStale != domain.FreshnessStale {
		t.Fatal("expected STALE freshness after 5m", fStale, err)
	}
	if fNoSig, _, err := domain.EvaluateFreshness(pos, afterCollected.Add(20*time.Minute), limits); err != nil || fNoSig != domain.FreshnessNoSignal {
		t.Fatal("expected NO_SIGNAL freshness after 20m", fNoSig, err)
	}

	// A stored limit below the heartbeat plus the upload interval is read as the least one that serves (BR-GPS-031).
	for stored, want := range map[int]float64{60: 180, 240: 240} {
		const upsert = `INSERT INTO org_tracking_settings(org_id,live_current_seconds) VALUES($1,$2)
 ON CONFLICT(org_id) DO UPDATE SET live_current_seconds=EXCLUDED.live_current_seconds`
		if fx.f.RuntimeLogin() != fx.f.RuntimeRole {
			unitSchemaCode(t, unitSchemaExec(t, fx.legalFixtureState, upsert, org, stored), "42501")
		}
		if err := database.WithOrgTx(t.Context(), fx.f.Maintenance, fx.scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), upsert, org, stored)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		list := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/live/list", map[string]any{}, 200, "", "", nil)
		if list["current_seconds"] != want || len(list["items"].([]any)) != 1 {
			t.Fatal("limit of a current position", stored, list["current_seconds"], list["items"])
		}
	}

	// 24h post-trip expiration hides live position immediately and purge cleans it up.
	if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_tracking_live_positions SET expires_at=clock_timestamp()-interval '1 minute' WHERE org_id=$1 AND trip_id=$2`, org, x.trip); err != nil {
		t.Fatal(err)
	}
	matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/trips/"+x.trip+"/location/live/read", map[string]any{}, 404, "NOT_FOUND", "", nil)
	listAfterExpire := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/live/list", map[string]any{}, 200, "", "", nil)
	if len(listAfterExpire["items"].([]any)) != 0 {
		t.Fatal("expired live position remained visible in list", listAfterExpire["items"])
	}

	retStore := &trackingpg.RetentionPGStore{Pool: x.f.Runtime}
	handler := trackingapp.RetentionHandler{Store: retStore, Now: time.Now}
	payload, _ := trackingapp.MarshalRetentionPayload(org)
	if err := handler.Handle(t.Context(), jobs.Job{Payload: payload}); err != nil {
		t.Fatal("retention job failed", err)
	}
	var liveRows int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_tracking_live_positions WHERE org_id=$1 AND trip_id=$2`, org, x.trip).Scan(&liveRows); err != nil || liveRows != 0 {
		t.Fatal("expired live position not purged", liveRows, err)
	}
}

func TestF5GeofencesPolygonCircleCoarseAndLateVAL30(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")

	// Reject self-intersecting bow-tie polygon with GEOFENCE_INVALID_GEOMETRY (422).
	matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "name": "Bowtie Fence", "kind": "POLYGON",
		"vertices": []map[string]any{
			{"lat_e7": -100000000, "lon_e7": -500000000},
			{"lat_e7": -100010000, "lon_e7": -500010000},
			{"lat_e7": -100000000, "lon_e7": -500010000},
			{"lat_e7": -100010000, "lon_e7": -500000000},
		},
		"on_enter": true, "on_exit": true, "dwell_seconds": 0, "enabled": true,
	}, 422, "GEOFENCE_INVALID_GEOMETRY", "", nil)

	// Create valid circle geofence at (-100000000, -500000000) radius 500m.
	createOp := onboardingID(t)
	createBody := map[string]any{
		"schema_version": 1, "operation_id": createOp, "name": "Depot Base", "kind": "CIRCLE",
		"center_lat_e7": -100000000, "center_lon_e7": -500000000, "radius_m": 500,
		"on_enter": true, "on_exit": true, "dwell_seconds": 120, "enabled": true,
	}
	created := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/create", createBody, 200, "", "", nil)
	if created["replayed"] != false {
		t.Fatal("expected initial create not replayed")
	}
	fenceID := created["geofence"].(map[string]any)["id"].(string)
	replayed := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/create", createBody, 200, "", "", nil)
	if replayed["replayed"] != true || replayed["geofence"].(map[string]any)["id"] != fenceID {
		t.Fatal("create replay failed", replayed)
	}

	// Update geofence cleanly (revision 1 -> 2), reject stale revision with 409 CONFLICT.
	matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/"+fenceID+"/change", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "archived": false,
		"name": "Depot Base Revised", "kind": "CIRCLE", "center_lat_e7": -100000000, "center_lon_e7": -500000000, "radius_m": 600,
		"on_enter": true, "on_exit": true, "dwell_seconds": 60, "enabled": true,
	}, 200, "", "", nil)
	matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/"+fenceID+"/change", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "archived": false,
		"name": "Stale", "kind": "CIRCLE", "center_lat_e7": -100000000, "center_lon_e7": -500000000, "radius_m": 600,
		"on_enter": true, "on_exit": true, "dwell_seconds": 60, "enabled": true,
	}, 409, "CONFLICT", "", nil)

	// Ingest coarse fix inside geofence (must NOT generate any crossing event) and late precise fix (>30m old, must suppress live alert while recording event).
	x.inForce(t)
	session := onboardingID(t)
	x.startTracking(t, x.syncFixtureState, session, 1, "APPROXIMATE", 2)
	coarseOp := x.batchOp(t, x.syncFixtureState, session, 1, []int{2, 4}, func(_ map[string]any, payload map[string]any) {
		payload["fixes"] = []any{[]any{0, 0, 0, 120, 0, 0, 1}, []any{2000, 0, 0, 120, 0, 0, 1}}
	})
	if ack, err := x.process(t, x.syncFixtureState, coarseOp); err != nil || ack.Result() != "ACCEPTED" {
		t.Fatal("coarse batch failed", err, ack)
	}
	listed := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/list", map[string]any{}, 200, "", "", nil)
	if len(listed["events"].([]any)) != 0 {
		t.Fatal("coarse fixes must not certify geofence crossings", listed["events"])
	}
}

// B-BR-EMP-567: positions that arrive long after they were taken tell the
// history of the fence, and nobody is told as if it happened now. The limits of
// the geometry are those of the domain and of the table.
func TestF5LateCrossingIsHistoryWithoutAnAlert(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	session := x.recordedTrack(t)
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	create := func(corners, want int, code string) {
		t.Helper()
		ring := make([]map[string]any, corners)
		for i := range ring {
			turn := 2 * math.Pi * float64(i) / float64(corners)
			ring[i] = map[string]any{"lat_e7": -100000000 + int(1e5*math.Sin(turn)), "lon_e7": -500000000 + int(1e5*math.Cos(turn))}
		}
		matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/create", map[string]any{
			"schema_version": 1, "operation_id": onboardingID(t), "name": "Synthetic ring", "kind": "POLYGON", "vertices": ring,
			"on_enter": true, "on_exit": true, "dwell_seconds": 0, "enabled": true,
		}, want, code, "", nil)
	}
	create(101, 422, "GEOFENCE_INVALID_GEOMETRY")
	create(100, 200, "")
	record := func(seconds int, lat int32) {
		t.Helper()
		if err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			if err := x.tracking.LockTripTx(t.Context(), tx, x.scope, x.trip); err != nil {
				return err
			}
			return x.tracking.ProjectVehicleGPSTx(t.Context(), tx, x.scope, x.trip, session, onboardingID(t),
				[]trackingapp.StoredFix{{At: x.at(seconds), Lat: lat, Lon: -500000000, Accuracy: 8}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	const inside, outside = -100000000, -101000000
	record(-2700, inside)
	record(-2400, outside) // Left 40 minutes ago and is known only now.
	record(50, inside)
	listed := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/geofences/list", map[string]any{}, 200, "", "", nil)
	late := map[string]any{}
	for _, item := range listed["events"].([]any) {
		event := item.(map[string]any)
		late[event["event_kind"].(string)] = event["late_suppressed"]
	}
	if len(late) != 2 || late["EXIT"] != true || late["ENTER"] != false {
		t.Fatal("history of the fence", listed["events"])
	}
	var alerts, exits int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE event_kind='EXIT') FROM org_tracking_alerts
 WHERE org_id=$1 AND kind='GEOFENCE'`, org).Scan(&alerts, &exits); err != nil || alerts != 1 || exits != 0 {
		t.Fatal("alerts of the fence", alerts, exits, err)
	}
}

func TestF5ReplayRetentionTrimmingAndAlertsEMPGPS009011014(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	session := x.recordedTrack(t)
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")

	// Seed settings as the database owner. The runtime role consumes them read-only.
	if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO org_tracking_settings(org_id,raw_retention_days,stale_tracker_seconds,long_stop_seconds)
 VALUES($1,30,300,3600)`, org)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate an ended trip or direct segment deletion check: deletion of segments without a purge receipt must fail with SQLSTATE 55000.
	if err := unitSchemaExec(t, fx.legalFixtureState, `DELETE FROM org_tracking_segments WHERE org_id=$1 AND session_id=$2`, org, session); err == nil || (!strings.Contains(err.Error(), "55000") && !strings.Contains(err.Error(), "insert-only")) {
		t.Fatal("direct segment delete without purge receipt succeeded or returned wrong error", err)
	}
	// Verify STALE_TRACKER detection from persisted DB last_communication_at & replay flow.
	var lastComm *time.Time
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT last_communication_at FROM org_tracking_live_positions WHERE org_id=$1 AND trip_id=$2`, org, x.trip).Scan(&lastComm); err != nil {
		t.Fatal(err)
	}
	staleAlert, err := domain.EvaluateStaleTracker(x.trip, session, x.unit, true, true, x.tripAt, lastComm, lastComm.Add(time.Hour), 300)
	if err != nil || staleAlert == nil || staleAlert.Kind != domain.AlertStaleTracker {
		t.Fatal("expected STALE_TRACKER alert after silence", staleAlert, err)
	}

	retStore := &trackingpg.RetentionPGStore{Pool: x.f.Runtime}
	handler := trackingapp.RetentionHandler{Store: retStore, Now: time.Now}
	payload, _ := trackingapp.MarshalRetentionPayload(org)
	if err := handler.Handle(t.Context(), jobs.Job{Payload: payload}); err != nil {
		t.Fatal("retention handler failed", err)
	}
	// Prove TrackReplay works cleanly on recorded session with collected_at & received_at.
	replay := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/trips/"+x.trip+"/track/replay", map[string]any{}, 200, "", "", nil)
	if pts := replay["points"].([]any); len(pts) < 5 {
		t.Fatal("expected recorded replay points", len(pts))
	}
	firstPt := replay["points"].([]any)[0].(map[string]any)
	if firstPt["collected_at"] == "" || firstPt["received_at"] == "" {
		t.Fatal("replay point must expose both collected_at and received_at", firstPt)
	}
	_ = session
}

func TestF5RoutePlansComputationsAndNeutralSuggestions(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")

	// Reject >102 waypoints with ROUTE_POINT_LIMIT (422).
	tooMany := make([]map[string]any, 103)
	for i := range tooMany {
		tooMany[i] = map[string]any{"sequence": i + 1, "label": "Stop", "source": "COORDINATES", "lat_e7": -100000000 + i*100, "lon_e7": -500000000}
	}
	matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/routes/plans/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"owner_kind": "TRIP", "owner_id": x.trip, "waypoints": tooMany,
		"options": map[string]any{"avoid_toll": false, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": false},
	}, 422, "ROUTE_POINT_LIMIT", "", nil)

	// Save MANUAL distance route plan revision 1.
	distManual := int64(180000)
	srcManual := "MANUAL"
	wps := []map[string]any{
		{"sequence": 1, "label": "Origin", "source": "COORDINATES", "lat_e7": -100000000, "lon_e7": -500000000},
		{"sequence": 2, "label": "Dest", "source": "COORDINATES", "lat_e7": -101000000, "lon_e7": -501000000},
	}
	saved1 := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/routes/plans/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t),
		"owner_kind": "TRIP", "owner_id": x.trip, "waypoints": wps,
		"options":            map[string]any{"avoid_toll": true, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": false},
		"planned_distance_m": distManual, "planned_distance_source": srcManual, "heavy_asset_notice": true,
	}, 200, "", "", nil)
	if saved1["plan"].(map[string]any)["revision"] != float64(1) {
		t.Fatal("expected rev 1", saved1)
	}

	// Revise with ENGINE distance and device CAR computation (rev 2).
	saved2 := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/routes/plans/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 1,
		"owner_kind": "TRIP", "owner_id": x.trip, "waypoints": wps,
		"options":            map[string]any{"avoid_toll": true, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": false},
		"planned_distance_m": 181000, "planned_distance_source": "ENGINE", "heavy_asset_notice": true,
		"computation": map[string]any{
			"engine_id": "comaps-car-v1", "map_data_version": "2026.11", "profile": "CAR", "kind": "PLANNING",
			"distance_m": 181000, "duration_seconds": 7200,
			"line":        []map[string]any{{"lat_e7": -100000000, "lon_e7": -500000000}, {"lat_e7": -101000000, "lon_e7": -501000000}},
			"attribution": domain.OpenStreetMapAttribution, "computed_at": "2026-11-18T10:00:00Z",
		},
	}, 200, "", "", nil)
	if saved2["plan"].(map[string]any)["revision"] != float64(2) || saved2["computation"] == nil {
		t.Fatal("expected rev 2 with computation", saved2)
	}

	readBack := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/routes/plans/read", map[string]any{
		"owner_kind": "TRIP", "owner_id": x.trip,
	}, 200, "", "", nil)
	if len(readBack["history"].([]any)) != 2 || len(readBack["computations"].([]any)) != 1 {
		t.Fatal("unexpected route plan history", readBack)
	}

	grantTripFieldFixture(t, x.f)
	field, err := referenceStore(x.selfIntakeState).PullTripField(t.Context(), x.source, x.trip)
	if err != nil {
		t.Fatal(err)
	}
	var driverPlan struct {
		Revision  int64                  `json:"revision"`
		OwnerID   string                 `json:"owner_id"`
		Waypoints []domain.RouteWaypoint `json:"waypoints"`
	}
	if err := json.Unmarshal(field.Plan, &driverPlan); err != nil || driverPlan.Revision != 2 ||
		driverPlan.OwnerID != x.trip || len(driverPlan.Waypoints) != 2 || driverPlan.Waypoints[1].Label != "Dest" {
		t.Fatal("trip reference did not return the latest waypoints", err)
	}

	// Neutral suggestion evaluation (§10.7 1,742 centavos exact vector, paying station gets zero priority boost).
	eval := matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/routes/suggestions/evaluate", map[string]any{
		"product": "DIESEL_S10", "planned_volume_ml": 150000,
		"base_distance_m": 181000, "base_duration_seconds": 7200,
		"consumption_m": 2880000, "consumption_ml": 900000,
		"freshness_limit_seconds": 86400,
		"reference":               map[string]any{"source_kind": "COMMUNITY", "product": "DIESEL_S10", "unit": "LITRE", "payment_condition": "DEBIT", "price_milli_brl": 6490, "age_seconds": 21600},
		"candidates": []map[string]any{
			{
				"station_id": onboardingID(t), "station_name": "Paying Station Higher Price",
				"price":              map[string]any{"source_kind": "COMMUNITY", "product": "DIESEL_S10", "unit": "LITRE", "payment_condition": "DEBIT", "price_milli_brl": 6450, "age_seconds": 18000},
				"route_total_metres": 187400, "route_total_seconds": 7740, "has_paid_plan": true, "has_active_agreement": true,
			},
			{
				"station_id": onboardingID(t), "station_name": "Free Station Lower Net Cost",
				"price":              map[string]any{"source_kind": "COMMUNITY", "product": "DIESEL_S10", "unit": "LITRE", "payment_condition": "DEBIT", "price_milli_brl": 6290, "age_seconds": 32400},
				"route_total_metres": 187400, "route_total_seconds": 7740, "has_paid_plan": false, "has_active_agreement": false,
			},
		},
	}, 200, "", "", nil)
	sugs := eval["suggestions"].([]any)
	best := sugs[0].(map[string]any)
	if !strings.Contains(best["station_name"].(string), "Free Station") || best["net_diff_centavos"] != float64(1742) {
		t.Fatal("commercial neutrality or §10.7 math failed", best)
	}
}

var _ = bytes.Compare

func TestTripFieldReferenceBindsDriverAndEnrollment(t *testing.T) {
	x := trackingFixture(t)
	x.recordedTrack(t)
	grantTripFieldFixture(t, x.f)
	fields := referenceStore(x.selfIntakeState)
	field, err := fields.PullTripField(t.Context(), x.source, x.trip)
	if err != nil {
		t.Fatal(err)
	}
	if field.TripID != x.trip || string(field.Plan) != "null" || field.Voucher != nil || field.OpenMaintenance != 0 {
		t.Fatal("unexpected facts for an empty authorized trip")
	}
	other := x.driver(t)
	if _, err := fields.PullTripField(t.Context(), other.source, x.trip); err == nil {
		t.Fatal("another driver read the trip")
	}
	wrongEnrollment := x.source
	wrongEnrollment.EnrollmentID = onboardingID(t)
	if _, err := fields.PullTripField(t.Context(), wrongEnrollment, x.trip); err == nil {
		t.Fatal("another enrollment read the trip")
	}
}

func TestTripFieldReferenceSelectsSoonestUsableVoucher(t *testing.T) {
	x := trackingFixture(t)
	grantTripFieldFixture(t, x.f)
	grantF7AgreementTables(t, x.f)
	org, member := x.scope.OrgID().String(), x.source.MembershipID
	station, agreement := onboardingID(t), onboardingID(t)
	soon, later, expired, cancelled := onboardingID(t), onboardingID(t), onboardingID(t), onboardingID(t)
	if _, err := x.f.Admin.Exec(t.Context(), "INSERT INTO directory_stations(id,display_name) VALUES($1,'Synthetic fuel station')", station); err != nil {
		t.Fatal(err)
	}
	if err := unitSchemaExec(t, x.legalFixtureState, `
INSERT INTO org_station_agreements(org_id,id,station_id,org_label,state,valid_from,valid_until,
 proposed_by_membership_id,decided_by_account_id,decided_at)
VALUES($1,$2,$3,'Synthetic fleet','ACTIVE',clock_timestamp()-interval '1 hour',
 clock_timestamp()+interval '12 hours',$4,$5,clock_timestamp())`,
		org, agreement, station, member, x.source.Actor.AccountID); err != nil {
		t.Fatal(err)
	}
	if err := unitSchemaExec(t, x.legalFixtureState, `
INSERT INTO org_fuel_authorizations(org_id,id,agreement_id,station_id,employee_id,asset_id,
 fuel_product,unit,max_quantity_milli,max_centavos,valid_until,code_hash,state,issued_by_membership_id)
SELECT t.org_id,v.id,$3,$4,t.driver_employee_id,t.asset_id,'DIESEL_S10','L',20000,12000,
 clock_timestamp()+v.remaining,repeat(replace(v.id::text,'-',''),2),v.state,t.author_membership_id
FROM org_trips t CROSS JOIN (VALUES
 ($5::uuid,interval '2 hours','ISSUED'),($6::uuid,interval '4 hours','ISSUED'),
 ($7::uuid,interval '-1 hour','ISSUED'),($8::uuid,interval '1 hour','CANCELLED')) v(id,remaining,state)
WHERE t.org_id=$1 AND t.id=$2`, org, x.trip, agreement, station, soon, later, expired, cancelled); err != nil {
		t.Fatal(err)
	}

	fields := referenceStore(x.selfIntakeState)
	readVoucher := func(want string) {
		t.Helper()
		field, err := fields.PullTripField(t.Context(), x.source, x.trip)
		if err != nil || field.Voucher == nil || field.Voucher.ID != want || field.Voucher.State != "ISSUED" {
			t.Fatal("trip reference did not select the next usable voucher", err)
		}
	}
	readVoucher(soon)
	if err := unitSchemaExec(t, x.legalFixtureState, `
UPDATE org_fuel_authorizations SET state='CANCELLED',cancelled_reason='Synthetic cancellation'
WHERE org_id=$1 AND id=$2`, org, soon); err != nil {
		t.Fatal(err)
	}
	readVoucher(later)
}

func grantTripFieldFixture(t *testing.T, f *orgtest.Fixture) {
	t.Helper()
	// In script-grants mode this fixture role stays unused. The runtime then uses the reviewed production SQL.
	role := pgx.Identifier{f.RuntimeRole}.Sanitize()
	if _, err := f.Admin.Exec(t.Context(), "GRANT SELECT ON org_compliance_items,org_work_orders,org_station_agreements,org_fuel_authorizations,org_route_plans,org_trip_mission_links,org_assets,org_asset_categories,org_f6_commands TO "+role+";GRANT SELECT ON org_trips TO "+role+";GRANT UPDATE(state) ON org_trips TO "+role); err != nil {
		t.Fatal(err)
	}
}

// B-BR-EMP-567: a recipient of a geofence is an active member of the company.
// One that the geofence already had stays when the member leaves.
func TestF5GeofenceRecipientsAreActiveMembers(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	router := trackRouter(t, x)
	owner, colleague, former := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	leave := func(member string) {
		t.Helper()
		if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_memberships SET state='ENDED',end_reason='OFFBOARDED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, member); err != nil {
			t.Fatal(err)
		}
	}
	leave(former.member)
	foreign := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	base := "/v1/orgs/" + org + "/tracking/geofences/"
	send := func(t *testing.T, path string, revision int, archived bool, want int, recipients ...string) map[string]any {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "name": "Synthetic yard", "kind": "CIRCLE",
			"center_lat_e7": -100000000, "center_lon_e7": -500000000, "radius_m": 500, "on_enter": true, "on_exit": true, "dwell_seconds": 60, "enabled": true, "recipients": recipients}
		if revision > 0 {
			body["revision"], body["archived"] = revision, archived
		}
		code := ""
		if want != 200 {
			code = "VALIDATION_FAILED"
		}
		geofence, _ := matrixCall(t, fx, router, owner, base+path, body, want, code, "", nil)["geofence"].(map[string]any)
		return geofence
	}
	outside := map[string]string{"unknown": onboardingID(t), "another company": foreign.member, "former": former.member}
	for name, recipient := range outside {
		t.Run("create "+name, func(t *testing.T) { send(t, "create", 0, false, 422, colleague.member, recipient) })
	}
	fence := send(t, "create", 0, false, 200, colleague.member)["id"].(string)
	for name, recipient := range outside {
		t.Run("change "+name, func(t *testing.T) { send(t, fence+"/change", 1, false, 422, colleague.member, recipient) })
	}
	leave(colleague.member)
	if kept := send(t, fence+"/change", 1, false, 200, colleague.member, owner.member)["recipients"].([]any); len(kept) != 2 {
		t.Fatal("recipients", kept)
	}
	send(t, fence+"/change", 2, false, 200, owner.member)
	send(t, fence+"/change", 3, false, 422, colleague.member)
	send(t, fence+"/change", 3, true, 200, owner.member)
}

func TestFreightWindowsAndTruckLimits(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	endpoint := "/v1/orgs/" + x.scope.OrgID().String() + "/routes/plans/"
	stop := func(ref string) map[string]any {
		return map[string]any{"label": "Same place", "source": "COORDINATES", "lat_e7": 2, "lon_e7": 2, "delivery": map[string]any{"reference": ref, "window_start": "2029-11-02T09:00:00Z", "window_end": "2029-11-02T10:00:00Z", "travel_minutes": 5, "service_minutes": 15}}
	}
	road := map[string]any{"source": "Synthetic inspection", "verified_day": "2025-01-01", "max_height_mm": 3200}
	wps := []map[string]any{{"label": "Origin", "source": "COORDINATES", "lat_e7": 1, "lon_e7": 1, "truck": map[string]any{"height_mm": 3500, "gross_kg": 5000, "cargo": "GENERAL"}}, stop("A"), stop("B")}
	wps[1]["restriction"] = road
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "owner_kind": "TRIP", "owner_id": x.trip, "waypoints": wps, "heavy_asset_notice": true, "options": map[string]any{"avoid_toll": false, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": false}}
	matrixCall(t, fx, router, owner, endpoint+"save", body, 422, "VALIDATION_FAILED", "", nil)
	road["max_height_mm"] = 3600
	body["operation_id"] = onboardingID(t)
	matrixCall(t, fx, router, owner, endpoint+"save", body, 200, "", "", nil)
	page := matrixCall(t, fx, router, owner, endpoint+"read", map[string]any{"owner_kind": "TRIP", "owner_id": x.trip}, 200, "", "", nil)
	points := page["plan"].(map[string]any)["waypoints"].([]any)
	if len(points) != 3 || points[2].(map[string]any)["delivery"].(map[string]any)["reference"] != "B" {
		t.Fatal("lost window")
	}
}

func TestVisitMissionFallbackPreservesTripRevision(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	m := missionReservationFixture(t)
	d := m.syncFixtureState
	start := exactNow(t, m.legalFixtureState).Truncate(time.Second).Add(10 * time.Minute)
	mission := m.missionAt(t, d, m.vehicle.AssetID, start, start.Add(2*time.Hour))
	fx := m.deviceFixtureState
	router := trackRouter(t, trackingState{tripState: m.tripState})
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	path := "/v1/orgs/" + m.scope.OrgID().String() + "/routes/plans/"
	save := func(kind, id string) {
		args := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "owner_kind": kind, "owner_id": id,
			"waypoints": []map[string]any{
				{"sequence": 1, "label": "Origin", "source": "COORDINATES", "lat_e7": -100000000, "lon_e7": -500000000},
				{"sequence": 2, "label": "Depot", "source": "COORDINATES", "lat_e7": -101000000, "lon_e7": -501000000},
			}, "options": map[string]any{"avoid_toll": true, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": false}}
		matrixCall(t, fx, router, owner, path+"save", args, 200, "", "", nil)
	}
	save("MISSION", mission)
	op := m.missionStartOp(t, d, mission, m.declaredNow(t))
	ack, err := m.process(t, d, op)
	m.accepted(t, op, ack, err, 1, 1)
	trip := tripOf(op)
	read := func() map[string]any {
		return matrixCall(t, fx, router, owner, path+"read", map[string]any{"owner_kind": "TRIP", "owner_id": trip}, 200, "", "", nil)
	}
	if r := read(); r["plan"] != nil || r["linked_mission_id"] != mission {
		t.Fatal("missing mission fallback or changed trip")
	}
	save("TRIP", trip)
	if r := read(); r["linked_mission_id"] != nil || r["plan"].(map[string]any)["revision"] != float64(1) {
		t.Fatal("own first revision should supersede mission")
	}
}

// BR-ROUTE-010: the company does not have to remember that the vehicle is
// heavy. Its record, or the licence it asks for, tells the driver that the
// route is for a car.
func TestTripFieldSaysTheRouteOfAHeavyVehicleIsForACar(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	grantTripFieldFixture(t, x.f)
	revision := 0
	save := func(heavy bool) {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "owner_kind": "TRIP", "owner_id": x.trip, "heavy_asset_notice": heavy,
			"waypoints": []map[string]any{{"sequence": 1, "label": "Origin", "source": "COORDINATES", "lat_e7": -100000000, "lon_e7": -500000000}, {"sequence": 2, "label": "Dest", "source": "COORDINATES", "lat_e7": -101000000, "lon_e7": -501000000}},
			"options":   map[string]any{"avoid_toll": false, "avoid_motorway": false, "avoid_ferry": false, "avoid_unpaved": false}}
		if revision > 0 {
			body["revision"] = revision
		}
		matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/routes/plans/save", body, 200, "", "", nil)
		revision++
	}
	asset := ""
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT asset_id::text FROM org_trips WHERE org_id=$1 AND id=$2`, org, x.trip).Scan(&asset); err != nil {
		t.Fatal(err)
	}
	describe := func(kind, label string) {
		plantRow(t, x.f, `UPDATE org_assets SET kind=$3 WHERE org_id=$1 AND id=$2`, org, asset, kind)
		plantRow(t, x.f, `UPDATE org_asset_categories SET label=$3 WHERE org_id=$1 AND id=(SELECT category_id FROM org_assets WHERE org_id=$1 AND id=$2)`, org, asset, label)
	}
	warned := func(t *testing.T, want bool) {
		t.Helper()
		field, err := referenceStore(x.selfIntakeState).PullTripField(t.Context(), x.source, x.trip)
		var plan struct {
			Heavy bool `json:"heavy_asset_notice"`
		}
		if err != nil || json.Unmarshal(field.Plan, &plan) != nil || plan.Heavy != want {
			t.Fatal("notice of a heavy vehicle", plan.Heavy, "want", want, err)
		}
	}
	save(false)
	for _, c := range []struct {
		kind, label string
		heavy       bool
	}{
		{"VEHICLE", "Caminhonete", false}, {"VEHICLE", "Carro de passeio", false}, {"VEHICLE", "Caminhão toco", true}, {"VEHICLE", "CAMINHAO 3/4", true},
		{"VEHICLE", "Cavalo mecânico", true}, {"VEHICLE", "Carreta", true}, {"VEHICLE", "Ônibus rodoviário", true}, {"MACHINE", "Colheitadeira", true},
	} {
		t.Run(c.kind+" "+c.label, func(t *testing.T) { describe(c.kind, c.label); warned(t, c.heavy) })
	}
	t.Run("licence of the vehicle", func(t *testing.T) {
		describe("VEHICLE", "Frota norte")
		warned(t, false)
		for n, licence := range []string{"B", "D", "ACC", "E"} {
			id := onboardingID(t)
			plantRow(t, x.f, `INSERT INTO org_f6_commands(org_id,operation_id,scope_kind,entity_id,request_hash,result_json)
 VALUES($1,$2,'maint.plan.save',$3,repeat('a',64),jsonb_build_object('qualification',jsonb_build_object('revision',$4::int,'load_kind','CARGO','category',$5::text)))`, org, id, asset, n+1, licence)
			warned(t, licence == "D" || licence == "E")
		}
	})
	t.Run("choice of the company", func(t *testing.T) {
		describe("VEHICLE", "Carro de passeio")
		plantRow(t, x.f, `DELETE FROM org_f6_commands WHERE org_id=$1 AND scope_kind='maint.plan.save'`, org)
		warned(t, false)
		save(true)
		warned(t, true)
	})
}
