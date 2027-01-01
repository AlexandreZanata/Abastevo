package adapters

import (
	"context"
	"time"

	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/jackc/pgx/v5"
)

func present[T any](v T, valid bool) *T {
	if !valid {
		return nil
	}
	return &v
}

func livePage(ctx context.Context, tx pgx.Tx, org string, request app.LiveListRequest, limits domain.FreshnessLimits, now time.Time, out *app.LiveListView) error {
	q := trackingq.New(tx)
	var trips []string
	var err error
	unchanged := map[string]bool{}
	switch {
	case request.PageAfter != nil:
		after := *request.PageAfter
		if after == "" {
			after = "00000000-0000-0000-0000-000000000000"
		}
		if request.WithoutTracking {
			rows, err := q.ExpectedWithoutRecording(ctx, trackingq.ExpectedWithoutRecordingParams{OrgID: org, AfterID: after, Unit: request.UnitID, PageSize: int32(request.Limit + 1)})
			if err != nil {
				return err
			}
			if len(rows) > request.Limit {
				rows = rows[:request.Limit]
				out.NextTripID = rows[len(rows)-1].Trip
			}
			for _, row := range rows {
				out.Items = append(out.Items, app.LiveTripView{TripID: row.Trip, AssetLabel: row.AssetLabel, UnitName: row.UnitLabel, MissingReason: row.Reason})
			}
			return nil
		}
		trips, err = q.LiveRoster(ctx, trackingq.LiveRosterParams{OrgID: org, AfterID: after, Unit: request.UnitID, Observed: timestamp(now), PageSize: int32(request.Limit + 1)})
		if err != nil {
			return err
		}
		if len(trips) > request.Limit {
			trips = trips[:request.Limit]
			out.NextTripID = trips[len(trips)-1]
		}
	case request.Watch != nil:
		ids := make([]string, len(request.Watch))
		known := make(map[string]int64, len(request.Watch))
		for i, v := range request.Watch {
			ids[i] = v.TripID
			known[v.TripID] = v.Revision
		}
		rows, err := q.LiveWatch(ctx, trackingq.LiveWatchParams{OrgID: org, Trips: ids, Unit: request.UnitID, Observed: timestamp(now)})
		if err != nil {
			return err
		}
		for _, row := range rows {
			out.MaxRevision = max(out.MaxRevision, row.Revision)
			if row.Revision == known[row.Trip] {
				unchanged[row.Trip] = true
				continue
			}
			trips = append(trips, row.Trip)
		}
	default:
		trips, err = q.LiveByRevision(ctx, trackingq.LiveByRevisionParams{OrgID: org, Since: request.SinceRevision, Unit: request.UnitID, Observed: timestamp(now), PageSize: int32(request.Limit)})
		if err != nil {
			return err
		}
	}
	if len(trips) > 0 {
		rows, err := q.LiveDetails(ctx, trackingq.LiveDetailsParams{OrgID: org, Trips: trips, Unit: request.UnitID})
		if err != nil {
			return err
		}
		for _, r := range rows {
			rec := app.LiveRecord{TripID: r.Trip, SessionID: r.Session, SessionState: r.Recording, TripState: r.Lifecycle,
				UnitID: r.UnitID, UnitName: r.UnitLabel, AssetID: r.Asset, AssetLabel: r.AssetLabel, DriverName: r.Driver,
				Revision: r.Revision, LastCommunicationAt: present(r.LastCommunicationAt.Time, r.LastCommunicationAt.Valid),
				ExpiresAt: present(r.ExpiresAt.Time, r.ExpiresAt.Valid)}
			rec.Fix = scanLiveFix(present(r.LatE7.Int32, r.LatE7.Valid), present(r.LonE7.Int32, r.LonE7.Valid), present(r.AccuracyM.Int32, r.AccuracyM.Valid),
				present(r.SpeedCmS.Int32, r.SpeedCmS.Valid), present(r.BearingDeg.Int16, r.BearingDeg.Valid), present(r.Coarse.Bool, r.Coarse.Valid),
				present(r.Source.String, r.Source.Valid), &r.Operation, present(r.CollectedAt.Time, r.CollectedAt.Valid), present(r.ReceivedAt.Time, r.ReceivedAt.Valid))
			if view, keep := app.ProjectLiveView(rec, limits, now); keep {
				out.MaxRevision = max(out.MaxRevision, view.Revision)
				out.Items = append(out.Items, view)
				unchanged[r.Trip] = true
			}
		}
	}
	out.RemovedTripIDs = []string{}
	for _, v := range request.Watch {
		if !unchanged[v.TripID] {
			out.RemovedTripIDs = append(out.RemovedTripIDs, v.TripID)
		}
	}
	return nil
}
