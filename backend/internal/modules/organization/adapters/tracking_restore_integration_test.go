//go:build integration

package adapters_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	trackingpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/adapters"
	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// VAL-38: a company stops reading the raw positions of a trip at the end of
// their period, with the retention job stopped. The job deletes them and keeps
// the summary. A backup that brings them back serves none of them and the next
// run deletes them again.
func TestExpiredPositionsAreNeverServedAfterARestore(t *testing.T) {
	x := trackingFixture(t)
	processingGrants(t, x)
	router := trackRouter(t, x)
	d, org := x.syncFixtureState, x.scope.OrgID().String()
	x.inForce(t)
	session := onboardingID(t)
	x.startTracking(t, d, session, 1, "PRECISE", 2)
	x.trackBatch(t, d, session, 1, westward(1, 601, 20, -500000000, 25340))
	end := x.finishOp(t, d, x.trip, x.at(700), nil)
	ack, err := x.tripState.process(t, d, end)
	x.tripState.accepted(t, end, ack, err, 2, 1)
	ended := x.eventOp(t, d, trackingapp.EndOperationType, session, x.at(700), "TRIP_COMPLETED")
	done, err := x.process(t, d, ended)
	x.accepted(t, ended, done, err, 3, trackingCounts{transitions: 1})
	if found, err := x.dispatcher().RunOnce(t.Context()); !found || err != nil {
		t.Fatal("processing job not run", found, err)
	}
	owner := matrixNewPerson(t, x.deviceFixtureState, router)
	matrixAssign(t, x.deviceFixtureState, owner, "OWNER", "ORG", "ACTIVE")
	admin := func(sql string, args ...any) {
		t.Helper()
		// The guards of the tables refuse a move in time and a restored row.
		if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role='replica'`); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), sql, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(when string, served bool) {
		t.Helper()
		trip := "/v1/orgs/" + org + "/trips/" + x.trip
		track := matrixCall(t, x.deviceFixtureState, router, owner, trip+"/track/read", map[string]any{}, 200, "", "", nil)
		replay := matrixCall(t, x.deviceFixtureState, router, owner, trip+"/track/replay", map[string]any{}, 200, "", "", nil)
		segments, _ := track["segments"].([]any)
		points, _ := replay["points"].([]any)
		if (len(segments) > 0) != served || (len(points) > 0) != served || replay["raw_expired"] == served {
			t.Errorf("%s: %d segments, %d points, expired %v", when, len(segments), len(points), replay["raw_expired"])
		}
		if summary, _ := replay["summary"].(map[string]any); summary == nil {
			t.Error(when, "the summary left")
		}
		if lines, _ := replay["simplified_lines"].([]any); len(lines) == 0 {
			t.Error(when, "the simplified line left")
		}
		if raw, _ := json.Marshal(track); !served && strings.Contains(string(raw), "lat_e7") {
			t.Error(when, "a position in the answer")
		}
	}
	run := func(when, want string) {
		t.Helper()
		handler := trackingapp.RetentionHandler{Store: &trackingpg.RetentionPGStore{Pool: x.f.Runtime}, Now: time.Now}
		if err := handler.Handle(t.Context(), jobs.Job{Payload: json.RawMessage(`{"version":1}`)}); err != nil {
			t.Fatal(when, err)
		}
		var segments, receipts int
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_tracking_segments WHERE org_id=$1),(SELECT count(*) FROM org_tracking_purge_receipts WHERE org_id=$1)`, org).Scan(&segments, &receipts); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(segments, " ", receipts); got != want {
			t.Errorf("%s: segments and receipts %s, want %s", when, got, want)
		}
	}

	read("inside the period", true)
	run("inside the period", "1 0")
	admin(`CREATE TABLE synthetic_backup AS SELECT * FROM org_tracking_segments WHERE org_id=$1`, org)
	admin(`UPDATE org_trip_finishes SET occurred_at=occurred_at-interval '400 days' WHERE org_id=$1 AND trip_id=$2`, org, x.trip)
	read("the job is stopped", false)
	run("first run", "0 1")
	read("after the run", false)
	run("second run", "0 1")

	admin(`INSERT INTO org_tracking_segments SELECT * FROM synthetic_backup`)
	admin(`DELETE FROM org_tracking_purge_receipts WHERE org_id=$1`, org)
	read("restored, before the job", false)
	run("run after the restore", "0 1")
	read("after the restore", false)

	// A second logical restore has to finish retention before readiness. A
	// missing summary keeps the gate closed until its processing completes.
	role, secret := x.f.ProvisionScriptRole(t)
	recovery := trackingpg.RetentionPGStore{Pool: x.f.ScriptRuntimePool(t, role, secret, 4)}
	admin(`INSERT INTO org_tracking_segments SELECT * FROM synthetic_backup`)
	admin(`DELETE FROM org_tracking_purge_receipts WHERE org_id=$1`, org)
	admin(`CREATE TABLE synthetic_summary_backup AS SELECT * FROM org_tracking_summaries WHERE org_id=$1`, org)
	admin(`DELETE FROM org_tracking_summaries WHERE org_id=$1`, org)
	admin(`REFRESH MATERIALIZED VIEW public.tracking_restore_generation`)
	if err := recovery.PurgeAfterRestore(t.Context()); err == nil {
		t.Fatal("expired segments without a summary opened traffic")
	}
	admin(`INSERT INTO org_tracking_summaries SELECT * FROM synthetic_summary_backup`)
	if err := recovery.PurgeAfterRestore(t.Context()); err != nil {
		t.Fatal("restore did not retry", err)
	}
	// Inspect before running another job, so the job cannot conceal a
	// missed purge during startup.
	var segments, receipts int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_tracking_segments WHERE org_id=$1),(SELECT count(*) FROM org_tracking_purge_receipts WHERE org_id=$1)`, org).Scan(&segments, &receipts); err != nil || segments != 0 || receipts != 1 {
		t.Fatal("restore did not purge exactly once before admitting traffic", segments, receipts, err)
	}
	read("after the startup gate", false)
	run("first scheduled pass after the startup gate", "0 1")
}
