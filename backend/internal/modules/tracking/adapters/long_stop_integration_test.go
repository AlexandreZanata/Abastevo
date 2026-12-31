//go:build integration

package adapters

import (
	"context"
	"math/rand/v2"
	"testing"
	"time"

	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

func longStopID(t *testing.T) string {
	t.Helper()
	id, err := jobs.NewUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// storeFixes writes one segment as the migration owner. The caller suspends the
// triggers, so a session needs no signed operation and no trip.
func storeFixes(t *testing.T, tx pgx.Tx, org, trip, session string, seq int, fixes []domain.TrackFix) {
	t.Helper()
	n := len(fixes)
	at, lat, lon, accuracy, coarse := make([]time.Time, n), make([]int32, n), make([]int32, n), make([]int32, n), make([]bool, n)
	speed, bearing := make([]*int32, n), make([]*int16, n)
	for i, f := range fixes {
		at[i], lat[i], lon[i], accuracy[i], coarse[i] = f.At, f.Lat, f.Lon, f.Accuracy, f.Coarse
	}
	var first, last *time.Time
	if n > 0 {
		first, last = &at[0], &at[n-1]
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO org_tracking_segments(org_id,operation_id,payload_digest,session_id,trip_id,seq,author_membership_id,enrollment_id,source,
 base_at,first_at,last_at,collected_at,lat_e7,lon_e7,accuracy_m,speed_cm_s,bearing_deg,coarse,points,received_count,stored_count,duplicate_count,outside_session_count,mock_count,
 dropped_accuracy,dropped_stale,dropped_jump,dropped_mock)
 SELECT $1,$2,'sha256:'||repeat('a',64),$3,$4,$5,$1,$1,'PHONE',clock_timestamp(),$6,$7,$8,$9,$10,$11,$12,$13,$14,
  (SELECT ST_SetSRID(ST_Collect(ST_MakePoint(p.lon/1e7,p.lat/1e7)),4326) FROM unnest($10::integer[],$9::integer[]) AS p(lon,lat)),
  $15::integer+CASE WHEN $15=0 THEN 1 ELSE 0 END,$15,CASE WHEN $15=0 THEN 1 ELSE 0 END,0,0,0,0,0,0`,
		org, longStopID(t), session, trip, seq, first, last, at, lat, lon, accuracy, speed, bearing, coarse, n); err != nil {
		t.Fatal("synthetic segment", err)
	}
}

// receiveFixes stores one segment and judges the stop as an upload does: the
// checkpoint of the batch before is on the live position of the trip.
func receiveFixes(t *testing.T, tx pgx.Tx, org, trip, session string, seq int, fixes []domain.TrackFix) {
	t.Helper()
	storeFixes(t, tx, org, trip, session, seq, fixes)
	stored := make([]app.StoredFix, len(fixes))
	for i, f := range fixes {
		stored[i] = app.StoredFix{At: f.At, Lat: f.Lat, Lon: f.Lon, Accuracy: f.Accuracy, Coarse: f.Coarse}
	}
	if len(stored) > 0 {
		judgeStop(t, tx, org, trip, session, seq, stored)
	}
}

func judgeStop(t *testing.T, tx pgx.Tx, org, trip, session string, seq int, fixes []app.StoredFix) {
	t.Helper()
	refs, radius, err := evaluateSessionLongStopTx(t.Context(), tx, org, trip, session, "", int32(seq), fixes)
	if err != nil {
		t.Fatal(seq, err)
	}
	if _, err := tx.Exec(t.Context(), `UPDATE org_tracking_live_positions SET stop_refs=$3,stop_radius=$4 WHERE org_id=$1 AND trip_id=$2`, org, trip, refs, radius); err != nil {
		t.Fatal(seq, err)
	}
}

// openLive is the live position that the start of a session writes.
func openLive(t *testing.T, tx pgx.Tx, org, trip, session string) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), `INSERT INTO org_tracking_live_positions(org_id,trip_id,session_id,last_communication_at) VALUES($1,$2,$3,clock_timestamp())`, org, trip, session); err != nil {
		t.Fatal(err)
	}
}

// sessionFixes reads every fix of the session in chronological order, the
// reference for the shorter read.
func sessionFixes(t *testing.T, tx pgx.Tx, org, session string) []domain.TrackFix {
	t.Helper()
	rows, err := tx.Query(t.Context(), `SELECT u.at,u.lat,u.lon,u.accuracy,u.coarse FROM org_tracking_segments s
 CROSS JOIN LATERAL unnest(s.collected_at,s.lat_e7,s.lon_e7,s.accuracy_m,s.coarse) AS u(at,lat,lon,accuracy,coarse)
 WHERE s.org_id=$1 AND s.session_id=$2 ORDER BY u.at`, org, session)
	if err != nil {
		t.Fatal(err)
	}
	fixes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.TrackFix, error) {
		var f domain.TrackFix
		err := row.Scan(&f.At, &f.Lat, &f.Lon, &f.Accuracy, &f.Coarse)
		return f, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return fixes
}

type storedStop struct {
	anchor              time.Time
	duration, threshold int64
}

func longStopAlerts(t *testing.T, tx pgx.Tx, org, session string) []storedStop {
	t.Helper()
	rows, err := tx.Query(t.Context(), `SELECT anchor_at,duration_seconds,threshold_seconds FROM org_tracking_alerts
 WHERE org_id=$1 AND session_id=$2 AND kind='LONG_STOP' ORDER BY created_at,anchor_at`, org, session)
	if err != nil {
		t.Fatal(err)
	}
	stops, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (storedStop, error) {
		var s storedStop
		err := row.Scan(&s.anchor, &s.duration, &s.threshold)
		return s, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return stops
}

// stopTimes names the checkpoint by the instants that decide an alert.
func stopTimes(s domain.StopCheckpoint) [3]time.Time {
	return [3]time.Time{s.Anchor.At.UTC(), s.Last.At.UTC(), s.Boundary.At.UTC()}
}

func sameStop(a, b domain.StopCheckpoint) bool { return stopTimes(a) == stopTimes(b) }

// tableReads counts the segments that this transaction took from the table.
func tableReads(t *testing.T, tx pgx.Tx) int64 {
	t.Helper()
	var n int64
	if err := tx.QueryRow(t.Context(), `SELECT COALESCE(seq_tup_read,0)+COALESCE(idx_tup_fetch,0) FROM pg_stat_xact_user_tables WHERE relname='org_tracking_segments'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// drive generates a session with moves, stops, coarse fixes, poor accuracy and
// silences, ending at end.
func drive(r *rand.Rand, n int, end time.Time) []domain.TrackFix {
	fixes := make([]domain.TrackFix, n)
	lat, lon, phase, left := int32(-235505200), int32(-466333080), 0, 0
	at := end
	for i := n - 1; i >= 0; i-- {
		if left == 0 {
			phase, left = r.IntN(4), 3+r.IntN(25)
			if phase > 1 {
				left *= 3
			}
		}
		left--
		step := time.Duration(60+r.IntN(180)) * time.Second
		switch phase {
		case 0: // on the road
			lat, lon, step = lat+int32(r.IntN(8000)), lon+int32(r.IntN(8000)), time.Duration(3+r.IntN(4))*time.Second
		case 1: // slow, around the radius of a stop
			lat += int32(r.IntN(16001) - 8000)
		default: // stopped, with some jitter
			lat, lon = lat+int32(r.IntN(401)-200), lon+int32(r.IntN(401)-200)
		}
		if r.IntN(60) == 0 {
			step = time.Duration(10+r.IntN(90)) * time.Minute
		}
		fixes[i] = domain.TrackFix{At: at.Truncate(time.Microsecond), Lat: lat, Lon: lon, Accuracy: int32(5 + r.IntN(40)), Coarse: r.IntN(12) == 0}
		if r.IntN(15) == 0 {
			fixes[i].Accuracy = 51 + int32(r.IntN(400))
		}
		at = at.Add(-step)
	}
	return fixes
}

// batches cuts a session into upload order: single fixes, runs, two segments
// that cover the same period, empty segments and segments that arrive late.
func batches(r *rand.Rand, fixes []domain.TrackFix) [][]domain.TrackFix {
	var out [][]domain.TrackFix
	for len(fixes) > 0 {
		n := min(1+r.IntN(12), len(fixes))
		if r.IntN(3) == 0 {
			n = 1
		}
		run := fixes[:n]
		fixes = fixes[n:]
		if n < 4 || r.IntN(4) != 0 {
			out = append(out, run)
			continue
		}
		var a, b []domain.TrackFix
		for i, f := range run {
			if i%2 == 0 {
				a = append(a, f)
			} else {
				b = append(b, f)
			}
		}
		out = append(out, a, b)
	}
	for range len(out) / 6 {
		i, j := r.IntN(len(out)), r.IntN(len(out))
		out[i], out[j] = out[j], out[i]
	}
	return append(out, nil)
}

// BR-GPS-016/038: a batch raises the same long-stop alert, with the same anchor
// and so the same dedup key, as a reading of the whole session, and a trip that
// keeps moving does not make each batch read the trip again.
func TestLongStopReadsOnlyTheEndOfTheSession(t *testing.T) {
	f := orgtest.New(t)
	org := f.Organizations[0].ID
	begin := func(t *testing.T) pgx.Tx {
		t.Helper()
		tx, err := f.Admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			t.Fatal(err)
		}
		return tx
	}

	t.Run("the same alerts as the whole session", func(t *testing.T) {
		tx := begin(t)
		if _, err := tx.Exec(t.Context(), `INSERT INTO org_tracking_settings(org_id,raw_retention_days,stale_tracker_seconds,long_stop_seconds) VALUES($1,90,900,3600)`, org); err != nil {
			t.Fatal(err)
		}
		raised, quiet := 0, 0
		for seed := range uint64(30) {
			r := rand.New(rand.NewPCG(seed, 391))
			trip, session := longStopID(t), longStopID(t)
			var want []storedStop
			openLive(t, tx, org, trip, session)
			for seq, fixes := range batches(r, drive(r, 40+r.IntN(260), time.Now().Add(-time.Duration(r.IntN(40))*time.Minute))) {
				receiveFixes(t, tx, org, trip, session, seq+1, fixes)
				all, now := sessionFixes(t, tx, org, session), time.Now()
				samples := make([]domain.StopSample, len(all))
				for i, fix := range all {
					samples[i] = domain.StopSample{TrackFix: fix, Seq: 1}
				}
				whole := domain.RebuildStop(samples)
				read, err := readStopTail(t.Context(), trackingq.New(tx), org, session)
				if err != nil || !sameStop(read, whole) {
					t.Fatalf("seed %d, segment %d: the read trail gives %v, the whole session %v, %v", seed, seq, stopTimes(read), stopTimes(whole), err)
				}
				alert, err := domain.EvaluateLongStop(trip, session, "", all, now, 3600)
				if err != nil {
					t.Fatal(err)
				}
				if alert == nil {
					quiet++
				} else {
					raised++
					known := false
					for _, w := range want {
						known = known || w.anchor.Equal(alert.AnchorAt)
					}
					if !known {
						want = append(want, storedStop{alert.AnchorAt, alert.DurationSeconds, alert.ThresholdSeconds})
					}
				}
				got := longStopAlerts(t, tx, org, session)
				same := len(got) == len(want)
				for i := 0; same && i < len(got); i++ {
					match := false
					for _, w := range want {
						match = match || w.anchor.Equal(got[i].anchor) && w.duration == got[i].duration && w.threshold == got[i].threshold
					}
					same = match
				}
				if !same {
					t.Fatalf("seed %d, segment %d: alerts %v, whole session %v", seed, seq, got, want)
				}
			}
		}
		if raised < 200 || quiet < 200 {
			t.Fatal("the generated sessions do not cover both answers", raised, quiet)
		}
	})

	t.Run("a long moving session is not read again", func(t *testing.T) {
		// Six hours at one fix every three seconds, one fix per batch.
		const segments = 7200
		trip, session, now := longStopID(t), longStopID(t), time.Now().UTC()
		fill, err := f.Admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = fill.Rollback(context.Background()) }()
		if _, err := fill.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			t.Fatal(err)
		}
		if _, err := fill.Exec(t.Context(), `INSERT INTO org_tracking_segments(org_id,operation_id,payload_digest,session_id,trip_id,seq,author_membership_id,enrollment_id,source,
 base_at,first_at,last_at,collected_at,lat_e7,lon_e7,accuracy_m,speed_cm_s,bearing_deg,coarse,points,received_count,stored_count,duplicate_count,outside_session_count,mock_count,
 dropped_accuracy,dropped_stale,dropped_jump,dropped_mock)
 SELECT $1,gen_random_uuid(),'sha256:'||repeat('a',64),$2,$3,k,$1,$1,'PHONE',v.at,v.at,v.at,ARRAY[v.at],ARRAY[v.lat],ARRAY[-466333080],ARRAY[8],ARRAY[1600],ARRAY[0::smallint],ARRAY[false],
  ST_SetSRID(ST_Multi(ST_MakePoint(-46.633308,v.lat/1e7)),4326),1,1,0,0,0,0,0,0,0
 FROM generate_series(1,$4::integer) k CROSS JOIN LATERAL(SELECT $5::timestamptz-make_interval(secs=>3*($4::integer-k)) AS at,-235505200+4300*k AS lat) v`,
			org, session, trip, segments, now); err != nil {
			t.Fatal(err)
		}
		if err := fill.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Admin.Exec(t.Context(), `ANALYZE org_tracking_segments`); err != nil {
			t.Fatal(err)
		}
		tx := begin(t)
		openLive(t, tx, org, trip, session)
		// The newest stored segment is the batch that each round judges.
		all := sessionFixes(t, tx, org, session)
		newest := all[len(all)-1]
		batch := []app.StoredFix{{At: newest.At, Lat: newest.Lat, Lon: newest.Lon, Accuracy: newest.Accuracy, Coarse: newest.Coarse}}
		// The server may replace the plan of a repeated statement by a generic one.
		// The first five rounds have no checkpoint, like a session from before it.
		for round := range 10 {
			if round <= 5 {
				if _, err := tx.Exec(t.Context(), `UPDATE org_tracking_live_positions SET stop_refs=NULL,stop_radius=NULL WHERE org_id=$1 AND trip_id=$2`, org, trip); err != nil {
					t.Fatal(err)
				}
			}
			before, started := tableReads(t, tx), time.Now()
			judgeStop(t, tx, org, trip, session, segments, batch)
			// Each batch then asks for the processing of a session that ended.
			if err := requestProcessing(t.Context(), tx, f.Organizations[0].Scope(t), session); err != nil {
				t.Fatal(err)
			}
			took, read := time.Since(started), tableReads(t, tx)-before
			t.Logf("%d of %d segments read in %s", read, segments, took)
			if read < 1 || read > 100 {
				t.Fatalf("one batch read %d of %d segments", read, segments)
			}
		}
		if got := longStopAlerts(t, tx, org, session); len(got) != 0 {
			t.Fatal("a moving session raised a long stop", got)
		}
	})
}
