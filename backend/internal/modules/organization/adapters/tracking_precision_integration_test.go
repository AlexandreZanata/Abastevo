//go:build integration

package adapters_test

import (
	"testing"
	"time"

	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// BR-GPS-007, BR-GPS-037: pruning and batching must agree with a full
// evaluation. A fix without sufficient precision cannot establish a first
// position, certify a crossing or make a delayed precise fix obsolete.
func TestTrackingScaleFencePrecisionMatchesFullEvaluation(t *testing.T) {
	x := trackingFixture(t)
	session := x.recordedTrack(t)
	trackReadGrants(t, x)
	ctx, org := t.Context(), x.scope.OrgID().String()
	const lat, lon = -100000000, -500000000
	circle := domain.GeofenceSpec{ID: onboardingID(t), Kind: domain.GeofenceCircle, CenterLat: lat, CenterLon: lon, RadiusMetres: 500, Enabled: true, OnEnter: true, OnExit: true, DwellSeconds: 60}
	polygon := domain.GeofenceSpec{ID: onboardingID(t), Kind: domain.GeofencePolygon, Enabled: true, OnEnter: true, OnExit: true, DwellSeconds: 60,
		Vertices: []domain.Point{{Lat: lat - 10000, Lon: lon - 10000}, {Lat: lat + 10000, Lon: lon - 10000}, {Lat: lat + 10000, Lon: lon + 10000}, {Lat: lat - 10000, Lon: lon + 10000}}}
	if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_tracking_geofences(org_id,id,name,kind,center_lat_e7,center_lon_e7,radius_m,vertices_lat_e7,vertices_lon_e7,on_enter,on_exit,dwell_seconds,revision)
          VALUES ($1,$2,'Test circle','CIRCLE',-100000000,-500000000,500,DEFAULT,DEFAULT,true,true,60,1),
                 ($1,$3,'Test polygon','POLYGON',NULL,NULL,NULL,ARRAY[-100010000,-99990000,-99990000,-100010000],ARRAY[-500010000,-500010000,-499990000,-499990000],true,true,60,1)`, org, circle.ID, polygon.ID); err != nil {
		t.Fatal(err)
	}
	fix := func(sec int, offset, accuracy int32, coarse bool) trackingapp.StoredFix {
		return trackingapp.StoredFix{At: x.at(sec), Lat: lat + offset, Lon: lon, Accuracy: accuracy, Coarse: coarse}
	}
	batches := [][]trackingapp.StoredFix{
		{fix(50, 100000, 8, true)},                           // coarse and far outside
		{fix(55, 0, 51, false)},                              // inaccurate even though it is central
		{fix(60, 0, 50, false), fix(100, 100000, 80, false)}, // first precise, inside
		{fix(70, 100000, 8, false)},                          // delayed exit before the inaccurate sample
		{fix(110, 10000, 8, false)},                          // northern polygon edge
		{fix(170, 10000, 8, false)},                          // dwell on that edge
		{fix(180, 10001, 8, false)},                          // one unit outside
		{fix(190, 44966, 8, false)},                          // adjacent fixes straddle the circle
		{fix(200, 44967, 8, false)},
		{fix(210, 100000, 8, false)}, // both outside and pruned
		{fix(220, 0, 8, false)},
	}
	var full []domain.TrackFix
	var last time.Time
	for i, batch := range batches {
		var stats trackingQueries
		if err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			if err := x.tracking.LockTripTx(ctx, tx, x.scope, x.trip); err != nil {
				return err
			}
			stats.Tx = tx
			return x.tracking.ProjectVehicleGPSTx(ctx, &stats, x.scope, x.trip, session, onboardingID(t), batch)
		}); err != nil {
			t.Fatal(err)
		}
		for _, f := range batch {
			full = append(full, domain.TrackFix{At: f.At, Lat: f.Lat, Lon: f.Lon, Accuracy: f.Accuracy, Coarse: f.Coarse})
			if !f.Coarse && f.Accuracy <= 50 {
				last = f.At
			}
		}
		t.Logf("batch=%d candidates=%d queries=%d", i, stats.candidates, stats.queries)
		if (i < 2 || i == 9) && stats.candidates != 0 {
			t.Errorf("batch %d evaluated irrelevant geometry", i)
		}
		for _, g := range []domain.GeofenceSpec{circle, polygon} {
			events, state := domain.EvaluateGeofence(g, x.trip, session, domain.GeofenceState{}, full, time.Now())
			var at *time.Time
			var inside, dwell bool
			err := x.f.Admin.QueryRow(ctx, `SELECT last_fix_at,inside,dwell_emitted FROM org_tracking_geofence_states
             WHERE org_id=$1 AND session_id=$2 AND geofence_id=$3`, org, session, g.ID).Scan(&at, &inside, &dwell)
			if !state.Known {
				if err != pgx.ErrNoRows {
					t.Errorf("batch %d: imprecise observation established %s state", i, g.Kind)
				}
				continue
			}
			if err != nil || at == nil || !at.Equal(last) || inside != state.Inside || dwell != state.DwellEmitted {
				t.Errorf("batch %d: %s status or time differs from precise history: %v", i, g.Kind, err)
			}
			rows, err := x.f.Admin.Query(ctx, `SELECT event_kind,fix_at FROM org_tracking_geofence_events
               WHERE org_id=$1 AND session_id=$2 AND geofence_id=$3 ORDER BY fix_at`, org, session, g.ID)
			if err != nil {
				t.Fatal(err)
			}
			seen := 0
			for rows.Next() {
				var kind string
				var instant time.Time
				if err := rows.Scan(&kind, &instant); err != nil {
					rows.Close()
					t.Fatal(err)
				}
				if seen >= len(events) || string(events[seen].Kind) != kind || !events[seen].FixAt.Equal(instant) {
					t.Errorf("batch %d: %s event %d differs from full evaluation", i, g.Kind, seen)
				}
				seen++
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if seen != len(events) {
				t.Errorf("batch %d: got %d %s events, want %d", i, seen, g.Kind, len(events))
			}
		}
	}
}
