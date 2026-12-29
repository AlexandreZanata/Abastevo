//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/jackc/pgx/v5"
)

// EMP-GPS-009: the panel refuses a replay above 4 MiB, so a trip of many hours
// is answered with fewer points and says how many it left out. No stored point
// is changed.
func TestTrackingReplayOfALongTripFitsThePanel(t *testing.T) {
	x := trackingFixture(t)
	fx := x.deviceFixtureState
	org := x.scope.OrgID().String()
	session := x.recordedTrack(t)
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	path := "/v1/orgs/" + org + "/trips/" + x.trip + "/track/replay"

	short := matrixCall(t, fx, router, owner, path, map[string]any{}, 200, "", "", nil)
	if short["omitted_count"] != float64(0) || len(short["points"].([]any)) != 5 {
		t.Fatal("a short trip must keep every point", short["omitted_count"], len(short["points"].([]any)))
	}

	// Thirty hours at one fix every three seconds, with a stop of one minute
	// every 200 fixes. The rows skip the intake, which has its own tests.
	const segments, each = 180, 200
	first := x.tripAt.Add(time.Hour).UTC().Truncate(time.Second)
	if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO org_tracking_segments(org_id,operation_id,payload_digest,session_id,trip_id,seq,author_membership_id,enrollment_id,source,
 base_at,first_at,last_at,collected_at,lat_e7,lon_e7,accuracy_m,speed_cm_s,bearing_deg,coarse,points,received_count,stored_count,duplicate_count,outside_session_count,mock_count,
 dropped_accuracy,dropped_stale,dropped_jump,dropped_mock)
 SELECT $1,gen_random_uuid(),'sha256:'||repeat('a',64),$2,$3,100+s,$1,$1,'PHONE',v.at[1],v.at[1],v.at[$5],v.at,v.lat,v.lon,v.accuracy,v.speed,v.bearing,v.coarse,v.points,$5,$5,0,0,0,0,0,0,0
 FROM generate_series(0,$4::integer-1) s CROSS JOIN LATERAL(SELECT array_agg($6::timestamptz+make_interval(secs=>3*(s*$5::integer+i)) ORDER BY i) AS at,
  array_agg(-235505200+1000*(s*$5+i) ORDER BY i) AS lat,array_agg(-466333080+i ORDER BY i) AS lon,array_agg(12) AS accuracy,
  array_agg(CASE WHEN i BETWEEN 100 AND 120 THEN 0 ELSE 1800 END ORDER BY i) AS speed,array_agg(181::smallint) AS bearing,array_agg(false) AS coarse,
  ST_SetSRID(ST_Collect(ST_MakePoint(-46,-23)),4326) AS points FROM generate_series(0,$5::integer-1) i) v`,
			org, session, x.trip, segments, each, first)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stored := func() (n int) {
		if err := x.f.Admin.QueryRow(context.Background(), `SELECT sum(stored_count) FROM org_tracking_segments WHERE org_id=$1 AND trip_id=$2`, org, x.trip).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	total := stored()

	long := matrixCall(t, fx, router, owner, path, map[string]any{}, 200, "", "", nil)
	raw, err := json.Marshal(long)
	if err != nil {
		t.Fatal(err)
	}
	points := long["points"].([]any)
	t.Logf("%d of %d points in %d bytes", len(points), total, len(raw))
	if len(raw) >= 4<<20 {
		t.Fatalf("the replay takes %d bytes", len(raw))
	}
	if len(points) > trackingapp.MaxReplayPoints || long["omitted_count"] != float64(total-len(points)) {
		t.Fatal("omitted points", len(points), long["omitted_count"], total)
	}
	at := func(i int) time.Time {
		v, err := time.Parse(time.RFC3339Nano, points[i].(map[string]any)["collected_at"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if end := first.Add(3 * (segments*each - 1) * time.Second); !at(len(points) - 1).Equal(end) {
		t.Fatal("the last point is missing", at(len(points)-1), end)
	}
	stops := 0
	for i := 1; i < len(points); i++ {
		zero := points[i].(map[string]any)["speed_cm_s"] == float64(0)
		if zero && points[i-1].(map[string]any)["speed_cm_s"] != float64(0) {
			began := at(i)
			for i+1 < len(points) && points[i+1].(map[string]any)["speed_cm_s"] == float64(0) {
				i++
			}
			if at(i).Sub(began) != time.Minute {
				t.Fatal("a stop lost its beginning or its end", began, at(i))
			}
			stops++
		}
	}
	if stops != segments || stored() != total {
		t.Fatal("stops or stored points changed", stops, stored(), total)
	}
}
