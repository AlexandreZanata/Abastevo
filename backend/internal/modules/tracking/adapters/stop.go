package adapters

import (
	"context"
	"slices"
	"time"

	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/jackc/pgx/v5/pgtype"
)

func timestamp(at time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: at.UTC(), Valid: true}
}

// Missing references include newly migrated sessions and purged segments.
// Neither absence nor an invalid checkpoint may be taken as an empty trip.
func restoreStop(rows []trackingq.ReadStopRow) (domain.StopCheckpoint, bool) {
	var s domain.StopCheckpoint
	if len(rows) != 3 || rows[0].StopRefs == nil {
		return s, false
	}
	if len(rows[0].StopRefs) == 0 {
		return s, true
	}
	out := []*domain.StopSample{&s.Anchor, &s.Last, &s.Boundary}
	for _, r := range rows {
		seq, ord := r.StopRefs[r.Slot-1], r.StopRefs[r.Slot]
		if r.Slot == 5 && seq == 0 {
			continue
		}
		if !r.AtTime.Valid {
			return s, false
		}
		*out[(r.Slot-1)/2] = domain.StopSample{Seq: seq, Ord: ord, TrackFix: domain.TrackFix{At: r.AtTime.Time.UTC(), Lat: r.Latitude, Lon: r.Longitude}}
	}
	s.Radius = rows[0].Radius
	return s, true
}

// LastAt is an upper bound for every fix in all following segments.
// Overlapping late segments can move the boundary, so stop only once that
// upper bound is reached. Each page is expanded at most once.
func readStopTail(ctx context.Context, q *trackingq.Queries, org, session string) (domain.StopCheckpoint, error) {
	cursor := trackingq.StopTailParams{OrgID: org, Session: session, BeforeAt: pgtype.Timestamptz{Valid: true, InfinityModifier: pgtype.Infinity}}
	var pending, tail []domain.StopSample
	for {
		rows, err := q.StopTail(ctx, cursor)
		if err != nil {
			return domain.StopCheckpoint{}, storeError(err)
		}
		for _, r := range rows {
			for i, t := range r.CollectedAt {
				f := domain.StopSample{Seq: r.Seq, Ord: int32(i + 1), TrackFix: domain.TrackFix{At: t.Time.UTC(), Lat: r.LatE7[i], Lon: r.LonE7[i], Accuracy: r.AccuracyM[i], Coarse: r.Coarse[i]}}
				if f.Precise() {
					pending = append(pending, f)
				}
			}
			cursor.BeforeAt, cursor.BeforeSeq = r.LastAt, r.Seq
		}
		slices.SortFunc(pending, func(a, b domain.StopSample) int { return a.At.Compare(b.At) })
		done := len(rows) < 16
		for len(pending) > 0 {
			n := len(pending) - 1
			f := pending[n]
			if !done && f.At.Before(cursor.BeforeAt.Time) {
				break
			}
			tail = append(tail, f)
			pending = pending[:n]
			if domain.Metres(domain.Point{Lat: f.Lat, Lon: f.Lon}, domain.Point{Lat: tail[0].Lat, Lon: tail[0].Lon}) > float64(domain.LongStopRadiusMetres) {
				done = true
				break
			}
		}
		if done {
			slices.Reverse(tail)
			return domain.RebuildStop(tail), nil
		}
	}
}

func evaluateSessionLongStopTx(ctx context.Context, db syncapp.DBTX, org, trip, session, unit string, seq int32, fixes []app.StoredFix) ([]int32, float64, error) {
	q := trackingq.New(db)
	rows, err := q.ReadStop(ctx, trackingq.ReadStopParams{OrgID: org, Trip: trip, Session: session})
	if err != nil {
		return nil, 0, storeError(err)
	}
	state, ok := restoreStop(rows)
	if ok {
		incoming := make([]domain.StopSample, len(fixes))
		for i, f := range fixes {
			incoming[i] = domain.StopSample{Seq: seq, Ord: int32(i + 1), TrackFix: domain.TrackFix{At: f.At.UTC().Truncate(time.Microsecond), Lat: f.Lat, Lon: f.Lon, Accuracy: f.Accuracy, Coarse: f.Coarse}}
		}
		state, ok = state.Advance(incoming)
	}
	if !ok {
		state, err = readStopTail(ctx, q, org, session)
		if err != nil {
			return nil, 0, err
		}
	}
	if state.Last.Seq == 0 {
		return []int32{}, 0, nil
	}
	if len(rows) > 0 {
		alert, err := state.Alert(trip, session, unit, rows[0].Observed.Time, int64(rows[0].Threshold))
		if err != nil {
			return nil, 0, app.ErrUnavailable
		}
		if alert != nil {
			if err = q.RecordStopAlert(ctx, trackingq.RecordStopAlertParams{OrgID: org, Trip: trip, Session: session, Unit: unit, AnchorAt: timestamp(alert.AnchorAt), ObservedAt: timestamp(alert.ObservedAt), DurationSeconds: alert.DurationSeconds, ThresholdSeconds: alert.ThresholdSeconds, RadiusM: alert.RadiusMetres}); err != nil {
				return nil, 0, storeError(err)
			}
		}
	}
	return []int32{state.Anchor.Seq, state.Anchor.Ord, state.Last.Seq, state.Last.Ord, state.Boundary.Seq, state.Boundary.Ord}, state.Radius, nil
}
