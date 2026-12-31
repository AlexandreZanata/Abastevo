//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"reflect"
	"strings"
	"testing"
	"time"

	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type trackingQueries struct {
	pgx.Tx
	queries, candidates int
}

func (c *trackingQueries) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.queries++
	return c.Tx.Exec(ctx, sql, args...)
}

func (c *trackingQueries) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.queries++
	return c.Tx.QueryRow(ctx, sql, args...)
}

type countedFences struct {
	pgx.Rows
	read *int
}

func (c countedFences) Next() bool {
	if c.Rows.Next() {
		*c.read++
		return true
	}
	return false
}

func (c *trackingQueries) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.queries++
	rows, err := c.Tx.Query(ctx, sql, args...)
	if err == nil && strings.Contains(sql, "FROM org_tracking_geofences") {
		rows = countedFences{rows, &c.candidates}
	}
	return rows, err
}

func TestTrackingScaleCandidateReadsAndMonotonicFences(t *testing.T) {
	x := trackingFixture(t)
	ctx := t.Context()
	org := x.scope.OrgID().String()
	session := x.recordedTrack(t)
	trackReadGrants(t, x)
	var total int
	record := func(sec int, lat int32) (int, int) {
		t.Helper()
		var stats trackingQueries
		var locked time.Duration
		err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			if err := x.tracking.LockTripTx(ctx, tx, x.scope, x.trip); err != nil {
				return err
			}
			stats.Tx = tx
			start := time.Now()
			err := x.tracking.ProjectVehicleGPSTx(ctx, &stats, x.scope, x.trip, session, onboardingID(t), []trackingapp.StoredFix{{At: x.at(sec), Lat: lat, Lon: -500000000, Accuracy: 8}})
			locked = time.Since(start)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("fences=%d queries=%d candidates=%d locked projection=%s", total, stats.queries, stats.candidates, locked)
		return stats.queries, stats.candidates
	}
	for _, n := range []int{1, 10, 100} {
		if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_tracking_geofences(org_id,id,name,kind,center_lat_e7,center_lon_e7,radius_m,on_enter,on_exit,dwell_seconds,revision)
 SELECT $1,gen_random_uuid(),'Synthetic '||i,'CIRCLE',CASE WHEN i=1 THEN -100000000 ELSE -200000000 END,-500000000,500,true,true,60,1
 FROM generate_series($2::integer,$3::integer) i`, org, total+1, n); err != nil {
			t.Fatal(err)
		}
		total = n
		count, candidates := record(50+n, -100000000)
		if count > 10 || candidates != 1 {
			t.Errorf("expected one candidate and bounded queries: %d, %d", count, candidates)
		}
	}
	if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_tracking_geofences(org_id,id,name,kind,vertices_lat_e7,vertices_lon_e7,on_enter,on_exit,dwell_seconds,revision)
 VALUES($1,gen_random_uuid(),'Synthetic polygon','POLYGON',ARRAY[-100010000,-99990000,-99990000,-100010000],ARRAY[-500010000,-500010000,-499990000,-499990000],true,true,60,1)`, org); err != nil {
		t.Fatal(err)
	}
	total++
	record(160, -101000000)
	record(170, -100000000)
	record(231, -100000000)
	record(240, -101000000)
	// Delayed phone and tracker samples must not undo the exit.
	op := x.batchOp(t, x.syncFixtureState, session, 3, []int{201, 211}, nil)
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 3, trackingCounts{segments: 1})
	record(220, -100000000)
	var inside, dwell, enter, exit int
	if err := x.f.Admin.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM org_tracking_geofence_states WHERE org_id=$1 AND (inside OR last_fix_at<>$2)),
 count(*) FILTER(WHERE event_kind='DWELL'),count(*) FILTER(WHERE event_kind='ENTER'),count(*) FILTER(WHERE event_kind='EXIT')
 FROM org_tracking_geofence_events WHERE org_id=$1`, org, x.at(240)).Scan(&inside, &dwell, &enter, &exit); err != nil || inside != 0 || dwell != 3 || enter != 2 || exit != 3 {
		t.Fatal(err, inside, dwell, enter, exit)
	}
}

func TestTrackingScaleSilenceWithoutReadersAndConcurrentRetries(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := trackingFixture(t)
	trackReadGrants(t, x)
	org := x.scope.OrgID().String()
	session := x.recordedTrack(t)
	ctx := t.Context()
	// The worker may read the operator's threshold but may never configure it.
	const configure = "INSERT INTO org_tracking_settings(org_id,stale_tracker_seconds) VALUES($1,300)"
	unitSchemaCode(t, unitSchemaExec(t, x.legalFixtureState, configure, org), "42501")
	if err := supplierAdminExec(t, x.f.Admin, org, configure, org); err != nil {
		t.Fatal(err)
	}
	var due time.Time
	if err := x.f.Admin.QueryRow(ctx, "SELECT silence_due_at FROM org_tracking_live_positions WHERE org_id=$1 AND trip_id=$2", org, x.trip).Scan(&due); err != nil {
		t.Fatal(err)
	}
	handle := func(when time.Time) error {
		h := trackingpg.SilenceHandler{Pool: x.f.Runtime, Now: func() time.Time { return when }}
		return h.Handle(ctx, jobs.Job{Kind: trackingpg.SilenceKind, Payload: []byte(`{"version":1}`)})
	}
	check := func(expect int) {
		t.Helper()
		var count int
		if err := x.f.Admin.QueryRow(ctx, `SELECT count(*) FROM org_tracking_alerts WHERE org_id=$1 AND kind='STALE_TRACKER' AND duration_seconds=301 AND threshold_seconds=300`, org).Scan(&count); err != nil || count != expect {
			t.Fatal(err, count)
		}
	}
	if err := handle(due.Add(-time.Microsecond)); err != nil {
		t.Fatal(err)
	}
	check(0)
	errors := make(chan error, 2)
	for range 2 {
		go func() { errors <- handle(due) }()
	}
	for range 2 {
		if err := <-errors; err != nil {
			t.Fatal(err)
		}
	}
	check(1)
	fx := x.deviceFixtureState
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	for _, n := range []int{1, 10} {
		for range n {
			matrixCall(t, fx, router, owner, "/v1/orgs/"+org+"/tracking/live/list", map[string]any{}, 200, "", "", nil)
		}
		check(1)
	}
	op := x.batchOp(t, x.syncFixtureState, session, 3, []int{42}, nil)
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 3, trackingCounts{segments: 1})
	var active bool
	if err := x.f.Admin.QueryRow(ctx, `SELECT silence_due_at IS NOT NULL FROM org_tracking_live_positions WHERE org_id=$1`, org).Scan(&active); err != nil || !active {
		t.Fatal("did not rearm", err)
	}
	x.lifecycle(t, x.syncFixtureState, tripapp.PauseOperationType, 1, 44)
	if err := x.f.Admin.QueryRow(ctx, `SELECT silence_due_at IS NOT NULL FROM org_tracking_live_positions WHERE org_id=$1`, org).Scan(&active); err != nil || active {
		t.Fatal("pause still armed", err)
	}
	if err := handle(due.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := x.f.Admin.QueryRow(ctx, `SELECT count(*) FROM org_tracking_alerts WHERE org_id=$1`, org).Scan(&total); err != nil || total != 1 {
		t.Fatal("unexpected duplicate", total, err)
	}
}

func TestTrackingScaleLiveWatchReplayAndAlertDeltas(t *testing.T) {
	x := trackingFixture(t)
	org := x.scope.OrgID().String()
	fx := x.deviceFixtureState
	session := x.recordedTrack(t)
	router := trackRouter(t, x)
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	call := func(path string, payload map[string]any) map[string]any {
		return matrixCall(t, fx, router, owner, "/v1/orgs/"+org+path, payload, 200, "", "", nil)
	}
	const live = "/tracking/live/list"
	replay := "/trips/" + x.trip + "/track/replay"
	start := call(live, map[string]any{"page_after": ""})
	items := start["items"].([]any)
	if len(items) != 1 || start["next_trip_id"] != "" {
		t.Fatal("invalid roster page")
	}
	old := items[0].(map[string]any)["revision"]
	watch := []any{map[string]any{"trip_id": x.trip, "revision": old}}
	same := call(live, map[string]any{"watch": watch, "alert_revision": start["alert_revision"]})
	if len(same["items"].([]any)) != 0 || same["alerts_unchanged"] != true {
		t.Fatal("duplicated unchanged view")
	}
	full := call(replay, map[string]any{})
	base := full["replay_revision"]
	if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_tracking_alerts(org_id,id,kind,trip_id,session_id,event_kind,anchor_at,observed_at,duration_seconds,threshold_seconds)
 VALUES($1,gen_random_uuid(),'STALE_TRACKER',$2,$3,'',clock_timestamp()-interval '301 seconds',clock_timestamp(),301,300)`, org, x.trip, session); err != nil {
		t.Fatal(err)
	}
	op := x.batchOp(t, x.syncFixtureState, session, 4, []int{16}, nil)
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 4, trackingCounts{segments: 1})
	changes := call(live, map[string]any{"watch": watch, "alert_revision": start["alert_revision"]})
	if len(changes["items"].([]any)) != 1 || len(changes["alerts"].([]any)) != 1 || changes["alert_revision"] == start["alert_revision"] {
		t.Fatal("missing position or alert")
	}
	mismatched := call(live, map[string]any{"watch": watch, "alert_revision": changes["alert_revision"], "known_alert_ids": []string{onboardingID(t)}})
	if mismatched["alerts_unchanged"] == true || len(mismatched["alerts"].([]any)) != 1 {
		t.Fatal("lost or mismatched alert membership did not recover")
	}
	delta := call(replay, map[string]any{"since_revision": base, "metadata_revision": full["metadata_revision"]})
	if delta["base_revision"] != base || len(delta["points"].([]any)) != 1 || delta["metadata_unchanged"] != true {
		t.Fatal("invalid replay delta")
	}
	merged := append(full["points"].([]any), delta["points"].([]any)...)
	fallback := call(replay, map[string]any{"since_revision": 999999999})
	if fallback["base_revision"] != float64(0) || !reflect.DeepEqual(fallback["points"], merged) {
		t.Fatal("discontinuous cursor did not reset")
	}
	size := func(v any) int { raw, _ := json.Marshal(v); return len(raw) }
	t.Logf("wire bytes full=%d delta=%d alerts=%d unchanged=%d", size(fallback), size(delta), size(changes), size(same))
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_tracking_live_positions SET expires_at=clock_timestamp()-interval '1 minute' WHERE org_id=$1 AND trip_id=$2`, org, x.trip); err != nil {
		t.Fatal(err)
	}
	gone := call(live, map[string]any{"watch": watch, "skip_alerts": true})
	if !reflect.DeepEqual(gone["removed_trip_ids"], []any{x.trip}) || len(gone["items"].([]any)) != 0 {
		t.Fatal("expired position retained")
	}
}

func TestTrackingAlertCaseConcurrentClaimResolveAndReopen(t *testing.T) {
	x := trackingFixture(t)
	org := x.scope.OrgID().String()
	fx := x.deviceFixtureState
	session := x.recordedTrack(t)
	router := trackRouter(t, x)
	managers := []matrixPerson{matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)}
	for _, person := range managers {
		matrixAssign(t, fx, person, "ADMIN", "ORG", "ACTIVE")
	}
	auditor := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	path := "/v1/orgs/" + org + "/tracking/"
	alert := onboardingID(t)
	if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_tracking_alerts(org_id,id,kind,trip_id,session_id,event_kind,anchor_at,observed_at,duration_seconds,threshold_seconds)
 VALUES($1,$4,'STALE_TRACKER',$2,$3,'',clock_timestamp()-interval '301 seconds',clock_timestamp(),301,300)`, org, x.trip, session, alert); err != nil {
		t.Fatal(err)
	}
	change, read := path+"alerts/cases/change", path+"alerts/cases/read"
	matrixCall(t, fx, router, auditor, read, map[string]any{"alert_id": alert}, 403, "FORBIDDEN", "gps.geofence.manage", nil)
	matrixCall(t, fx, router, managers[0], read, map[string]any{"alert_id": onboardingID(t)}, 404, "NOT_FOUND", "", nil)
	due := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	command := func(action, note string, revision int) map[string]any {
		req := map[string]any{"alert_id": alert, "schema_version": 1, "operation_id": onboardingID(t), "action": action, "revision": revision, "note": note}
		if action == "CLAIM" || action == "REOPEN" {
			req["due_at"] = due
		}
		return req
	}
	cmds := []map[string]any{command("CLAIM", "", 1), command("CLAIM", "", 1)}
	matrixCall(t, fx, router, auditor, change, cmds[0], 403, "FORBIDDEN", "gps.geofence.manage", nil)
	type result struct{ index, status int }
	results := make(chan result, 2)
	for i := range managers {
		go func() { results <- result{i, matrixCallStatus(t, fx, router, managers[i], change, cmds[i])} }()
	}
	a, b := <-results, <-results
	if a.status != 200 {
		a, b = b, a
	}
	if a.status != 200 || b.status != 409 {
		t.Fatal(a, b)
	}
	winner, other := managers[a.index], managers[b.index]
	got := matrixCall(t, fx, router, winner, change, cmds[a.index], 200, "", "", nil)
	if got["replayed"] != true || got["current"].(map[string]any)["owner_membership_id"] != winner.member {
		t.Fatal("replayed claim changed owner")
	}
	conflict := command("RESOLVE", "fixed", 2)
	matrixCall(t, fx, router, other, change, conflict, 409, "CONFLICT", "", nil)
	matrixCall(t, fx, router, other, change, command("ESCALATE", "requires manager", 2), 200, "", "", nil)
	matrixCall(t, fx, router, other, change, command("CLAIM", "", 3), 200, "", "", nil)
	matrixCall(t, fx, router, other, change, command("RESOLVE", "checked by support", 4), 200, "", "", nil)
	snapshot := matrixCall(t, fx, router, winner, path+"live/list", map[string]any{}, 200, "", "", nil)
	if snapshot["case_statuses"].(map[string]any)[alert] != "RESOLVED" {
		t.Fatal("live closure missing")
	}
	closed := matrixCall(t, fx, router, winner, read, map[string]any{"closed": true}, 200, "", "", nil)
	if len(closed["items"].([]any)) != 1 {
		t.Fatal("closed queue missing alert")
	}
	reopened := matrixCall(t, fx, router, winner, change, command("REOPEN", "additional investigation", 5), 200, "", "", nil)
	if len(reopened["items"].([]any)) != 5 || reopened["items"].([]any)[1].(map[string]any)["note"] != "checked by support" {
		t.Fatal("decision history lost")
	}
	delta := matrixCall(t, fx, router, winner, path+"live/list", map[string]any{"known_alert_ids": []string{alert}, "alert_revision": snapshot["alert_revision"]}, 200, "", "", nil)
	if delta["case_statuses"].(map[string]any)[alert] != "ASSIGNED" || delta["alert_revision"] == snapshot["alert_revision"] || len(delta["alerts"].([]any)) != 0 {
		t.Fatal("reopening not propagated")
	}
	var counts int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='tracking.alert.decided'`, org).Scan(&counts); err != nil || counts != 5 {
		t.Fatal(err, counts)
	}
}

type watermarkCapture struct {
	pgx.Tx
	query string
	args  []any
}

func (c *watermarkCapture) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.query, c.args = sql, args
	return c.Tx.QueryRow(ctx, sql, args...)
}

func TestTrackingScaleOpenWatermarkDoesNotCountSegments(t *testing.T) {
	x := trackingFixture(t)
	session := x.recordedTrack(t)
	ctx := t.Context()
	if err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		capture := &watermarkCapture{Tx: tx}
		_, err := trackingq.New(capture).EndedWatermark(ctx, trackingq.EndedWatermarkParams{OrgID: x.scope.OrgID().String(), Session: session})
		if err != pgx.ErrNoRows {
			t.Fatalf("open session watermark: %v", err)
		}
		rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF) "+capture.query, capture.args...)
		if err != nil {
			return err
		}
		plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		text := strings.Join(plan, "\n")
		if !strings.Contains(text, "org_tracking_segments") || strings.Count(text, "Aggregate (never executed)") < 2 {
			t.Fatal(text)
		}
		t.Log(text)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Measure the worker's actual checked-row count independently of the
// number of authenticated readers. The end of the trip must cancel a
// pending deadline even if the tracker never submits a final batch.
func TestTrackingScaleSilenceChecksPerSessionAndTripEnd(t *testing.T) {
	x := trackingFixture(t)
	ctx, org := t.Context(), x.scope.OrgID().String()
	trackReadGrants(t, x)
	session := x.recordedTrack(t)
	fx, router := x.deviceFixtureState, trackRouter(t, x)
	var managers []matrixPerson
	for range 10 {
		reader := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, reader, "ADMIN", "ORG", "ACTIVE")
		managers = append(managers, reader)
	}
	deadline := func() *time.Time {
		t.Helper()
		var at *time.Time
		if err := x.f.Admin.QueryRow(ctx, "SELECT silence_due_at FROM org_tracking_live_positions WHERE org_id=$1 AND session_id=$2", org, session).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	check := func(at time.Time, expected int64) {
		t.Helper()
		var checked int64
		err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			var e error
			checked, e = trackingq.New(tx).RevalidateSilence(ctx, trackingq.RevalidateSilenceParams{OrgID: org, Observed: pgtype.Timestamptz{Time: at, Valid: true}})
			return e
		})
		if err != nil || checked != expected {
			t.Fatalf("checked=%d want=%d err=%v", checked, expected, err)
		}
	}
	for i, n := range []int{0, 1, 10} {
		due := deadline()
		if due == nil {
			t.Fatal("recording is not scheduled")
		}
		check(due.Add(-time.Microsecond), 0)
		for _, manager := range managers[:n] {
			matrixCall(t, fx, router, manager, "/v1/orgs/"+org+"/tracking/live/list", map[string]any{}, 200, "", "", nil)
		}
		if after := deadline(); after == nil || !after.Equal(*due) {
			t.Fatal("reader changed the deadline")
		}
		when := due.Add(time.Duration(i*29) * time.Second)
		check(when, 1)
		check(when.Add(time.Minute), 0)
		var count int
		var delay int64
		if err := x.f.Admin.QueryRow(ctx, `SELECT count(*),max(duration_seconds-threshold_seconds-1)
            FROM org_tracking_alerts WHERE org_id=$1 AND session_id=$2 AND kind='STALE_TRACKER'`, org, session).Scan(&count, &delay); err != nil || count != i+1 || delay != int64(i*29) {
			t.Fatalf("alerts=%d delay=%d err=%v", count, delay, err)
		}
		t.Logf("readers=%d checked=1 repeats=0 cumulative_alerts=%d simulated_delay_seconds=%d", n, count, delay)
		// Keep the next communication on the same simulated clock as
		// the worker. The ordinary intake path uses the wall clock.
		if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_tracking_live_positions
            SET last_communication_at=$3 WHERE org_id=$1 AND session_id=$2`, org, session, when.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	due := deadline()
	if due == nil {
		t.Fatal("new communication did not rearm")
	}
	x.lifecycle(t, x.syncFixtureState, tripapp.CancelOperationType, 1, 50)
	if deadline() != nil {
		t.Fatal("cancelled trip stayed armed")
	}
	check(due.Add(time.Hour), 0)
}
