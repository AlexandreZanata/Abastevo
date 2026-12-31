package adapters

import (
	"context"
	"sort"
	"time"

	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
)

func hasLiveSchemaTx(ctx context.Context, q syncapp.DBTX) (bool, error) {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('org_tracking_live_positions') IS NOT NULL`).Scan(&ok); err != nil {
		return false, storeError(err)
	}
	return ok, nil
}

func touchLiveSessionTx(ctx context.Context, q syncapp.DBTX, scope kernel.OrgScope, tripID, sessionID string) error {
	ok, err := hasLiveSchemaTx(ctx, q)
	if err != nil || !ok {
		return err
	}
	var exp *time.Time
	err = q.QueryRow(ctx, `SELECT COALESCE(
 (SELECT f.occurred_at + interval '24 hours' FROM org_trip_finishes f WHERE f.org_id=$1 AND f.trip_id=$2),
 (SELECT tr.occurred_at + interval '24 hours' FROM org_trip_transitions tr WHERE tr.org_id=$1 AND tr.trip_id=$2 AND tr.command='CANCEL' LIMIT 1)
)`, scope.OrgID().String(), tripID).Scan(&exp)
	if err != nil {
		return storeError(err)
	}
	_, err = q.Exec(ctx, `INSERT INTO org_tracking_live_positions(org_id,trip_id,session_id,last_communication_at,expires_at)
 VALUES($1,$2,$3,clock_timestamp(),$4)
 ON CONFLICT(org_id,trip_id) DO UPDATE SET
  last_communication_at=GREATEST(COALESCE(org_tracking_live_positions.last_communication_at,clock_timestamp()),clock_timestamp()),
  expires_at=COALESCE(EXCLUDED.expires_at,org_tracking_live_positions.expires_at)`,
		scope.OrgID().String(), tripID, sessionID, exp)
	if err != nil {
		return storeError(err)
	}
	return nil
}

// ProjectVehicleGPSTx is called only inside an authorized connector transaction
// holding the trip lock. It never inserts or rewrites a phone track segment.
func (s *Store) ProjectVehicleGPSTx(ctx context.Context, tx syncapp.DBTX, scope kernel.OrgScope, trip, session, operation string, fixes []app.StoredFix) error {
	q, err := s.port(ctx, tx, scope)
	if err != nil {
		return err
	}
	if len(fixes) == 0 || len(fixes) > app.MaxFixes {
		return app.ErrMalformed
	}
	return projectSegmentLiveAndAlertsTx(ctx, q, scope, trip, session, operation, "VEHICLE_GPS", 0, fixes)
}

func projectSegmentLiveAndAlertsTx(ctx context.Context, q syncapp.DBTX, scope kernel.OrgScope, tripID, sessionID, operationID, source string, seq int32, fixes []app.StoredFix) error {
	ok, err := hasLiveSchemaTx(ctx, q)
	if err != nil || !ok {
		return err
	}
	org := scope.OrgID().String()
	var exp *time.Time
	var unitID string
	if err := q.QueryRow(ctx, `SELECT COALESCE(t.unit_id::text,''), COALESCE(
 (SELECT f.occurred_at + interval '24 hours' FROM org_trip_finishes f WHERE f.org_id=$1 AND f.trip_id=$2),
 (SELECT tr.occurred_at + interval '24 hours' FROM org_trip_transitions tr WHERE tr.org_id=$1 AND tr.trip_id=$2 AND tr.command='CANCEL' LIMIT 1)
) FROM org_trips t WHERE t.org_id=$1 AND t.id=$2`, org, tripID).Scan(&unitID, &exp); err != nil {
		return storeError(err)
	}
	if len(fixes) == 0 {
		if _, err := q.Exec(ctx, `INSERT INTO org_tracking_live_positions(org_id,trip_id,session_id,last_communication_at,expires_at)
 VALUES($1,$2,$3,clock_timestamp(),$4)
 ON CONFLICT(org_id,trip_id) DO UPDATE SET
  last_communication_at=GREATEST(COALESCE(org_tracking_live_positions.last_communication_at,clock_timestamp()),clock_timestamp()),
  expires_at=COALESCE(EXCLUDED.expires_at,org_tracking_live_positions.expires_at)`, org, tripID, sessionID, exp); err != nil {
			return storeError(err)
		}
		return nil
	}
	var refs []int32
	var radius float64
	if source == "PHONE" {
		refs, radius, err = evaluateSessionLongStopTx(ctx, q, org, tripID, sessionID, unitID, seq, fixes)
		if err != nil {
			return err
		}
	}
	latest := fixes[0]
	for _, f := range fixes[1:] {
		if f.At.After(latest.At) {
			latest = f
		}
	}
	if _, err := q.Exec(ctx, `INSERT INTO org_tracking_live_positions(
 org_id,trip_id,session_id,collected_at,received_at,last_communication_at,lat_e7,lon_e7,accuracy_m,speed_cm_s,bearing_deg,coarse,source,operation_id,expires_at,stop_refs,stop_radius
) VALUES($1,$2,$3,$4,clock_timestamp(),clock_timestamp(),$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
 ON CONFLICT(org_id,trip_id) DO UPDATE SET
  collected_at=EXCLUDED.collected_at,
  received_at=EXCLUDED.received_at,
  last_communication_at=EXCLUDED.last_communication_at,
  lat_e7=EXCLUDED.lat_e7,
  lon_e7=EXCLUDED.lon_e7,
  accuracy_m=EXCLUDED.accuracy_m,
  speed_cm_s=EXCLUDED.speed_cm_s,
  bearing_deg=EXCLUDED.bearing_deg,
  coarse=EXCLUDED.coarse,
  source=EXCLUDED.source,
  operation_id=EXCLUDED.operation_id,
  stop_refs=COALESCE(EXCLUDED.stop_refs,org_tracking_live_positions.stop_refs),
  stop_radius=CASE WHEN EXCLUDED.stop_refs IS NULL THEN org_tracking_live_positions.stop_radius ELSE EXCLUDED.stop_radius END,
  expires_at=COALESCE(EXCLUDED.expires_at,org_tracking_live_positions.expires_at)`,
		org, tripID, sessionID, latest.At.UTC(), latest.Lat, latest.Lon, latest.Accuracy, latest.Speed, latest.Bearing, latest.Coarse, source, operationID, exp, refs, radius); err != nil {
		return storeError(err)
	}
	if err := evaluateSessionGeofencesTx(ctx, q, org, tripID, sessionID, unitID, fixes); err != nil {
		return err
	}
	return nil
}

func evaluateSessionGeofencesTx(ctx context.Context, q syncapp.DBTX, org, tripID, sessionID, unitID string, fixes []app.StoredFix) error {
	// Approximate samples can describe the live signal, but advancing a
	// fence watermark with one would suppress a delayed precise crossing.
	batch := make([]domain.TrackFix, 0, len(fixes))
	for _, f := range fixes {
		point := domain.TrackFix{At: f.At.UTC().Truncate(time.Microsecond), Lat: f.Lat, Lon: f.Lon, Accuracy: f.Accuracy, Coarse: f.Coarse}
		if point.Precise() {
			batch = append(batch, point)
		}
	}
	if len(batch) == 0 {
		return nil
	}
	qx := trackingq.New(q)
	west, east, south, north := batch[0].Lon, batch[0].Lon, batch[0].Lat, batch[0].Lat
	for _, f := range batch[1:] {
		west, east = min(west, f.Lon), max(east, f.Lon)
		south, north = min(south, f.Lat), max(north, f.Lat)
	}
	sort.SliceStable(batch, func(i, j int) bool { return batch[i].At.Before(batch[j].At) })
	latest := timestamp(batch[len(batch)-1].At)
	fences, err := qx.FenceCandidates(ctx, trackingq.FenceCandidatesParams{OrgID: org, Trip: tripID, Session: sessionID, Unit: unitID,
		LastFix: latest, West: float64(west) / 1e7, East: float64(east) / 1e7, South: float64(south) / 1e7, North: float64(north) / 1e7})
	if err != nil {
		return storeError(err)
	}
	if len(fences) == 0 {
		return nil
	}
	update := trackingq.ApplyFenceBatchParams{OrgID: org, Trip: tripID, Session: sessionID, Unit: unitID, LastFix: latest, Observed: fences[0].Observed}
	for _, row := range fences {
		spec := domain.GeofenceSpec{ID: row.Fence, Kind: domain.GeofenceKind(row.Kind), CenterLat: row.Lat, CenterLon: row.Lon, RadiusMetres: row.Radius,
			OnEnter: row.OnEnter, OnExit: row.OnExit, Enabled: true, DwellSeconds: row.DwellSeconds}
		for i, lat := range row.VerticesLatE7 {
			spec.Vertices = append(spec.Vertices, domain.Point{Lat: lat, Lon: row.VerticesLonE7[i]})
		}
		state := domain.GeofenceState{Known: row.Known, Inside: row.Occupied, DwellEmitted: row.Emitted, EnteredAt: row.EnteredAt.Time.UTC()}
		// Phone uploads and signed vehicle batches can arrive in either order.
		// A delayed fix cannot undo a crossing or restart dwell time.
		first := sort.Search(len(batch), func(i int) bool { return !row.LastFixAt.Valid || batch[i].At.After(row.LastFixAt.Time) })
		events, next := domain.EvaluateGeofence(spec, tripID, sessionID, state, batch[first:], update.Observed.Time)
		update.Fences = append(update.Fences, row.Fence)
		update.Inside = append(update.Inside, next.Inside)
		update.Emitted = append(update.Emitted, next.DwellEmitted)
		at := timestamp(next.EnteredAt)
		at.Valid = !next.EnteredAt.IsZero()
		update.Entered = append(update.Entered, at)
		for _, event := range events {
			update.EventFences = append(update.EventFences, row.Fence)
			update.Kinds = append(update.Kinds, string(event.Kind))
			update.Late = append(update.Late, event.LateSuppressed)
			update.Instants = append(update.Instants, timestamp(event.FixAt))
		}
	}
	if err := qx.ApplyFenceBatch(ctx, update); err != nil {
		return storeError(err)
	}
	return nil
}

func tripRetentionWindowTx(ctx context.Context, q syncapp.DBTX, scope kernel.OrgScope, tripID string) (effectiveEnd *time.Time, retentionDays int, dbNow time.Time, err error) {
	org := scope.OrgID().String()
	retentionDays = domain.DefaultRawRetentionDays
	err = q.QueryRow(ctx, `SELECT
 COALESCE((SELECT f.occurred_at FROM org_trip_finishes f WHERE f.org_id=$1 AND f.trip_id=$2),
  (SELECT tr.occurred_at FROM org_trip_transitions tr WHERE tr.org_id=$1 AND tr.trip_id=$2 AND tr.command='CANCEL' LIMIT 1)),
 COALESCE((SELECT s.raw_retention_days FROM org_tracking_settings s WHERE s.org_id=$1), $3),
 clock_timestamp()`,
		org, tripID, domain.DefaultRawRetentionDays).Scan(&effectiveEnd, &retentionDays, &dbNow)
	if err != nil {
		return nil, 0, time.Time{}, storeError(err)
	}
	if effectiveEnd != nil {
		utc := effectiveEnd.UTC()
		effectiveEnd = &utc
	}
	return effectiveEnd, retentionDays, dbNow.UTC(), nil
}
