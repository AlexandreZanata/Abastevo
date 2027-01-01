package adapters

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	qintel "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// orderStep is the moment at which a step of an order happened: the one that
// the request states, or now. It is never in the future nor before the step
// that it follows.
type orderStep struct {
	at   time.Time
	zone string
}

func orderMoment(ctx context.Context, tx pgx.Tx, org, asset, stated string, after pgtype.Timestamptz) (orderStep, error) {
	clock, err := qintel.New(tx).OrderClock(ctx, qintel.OrderClockParams{OrgID: org, AssetID: asset})
	if err != nil {
		return orderStep{}, mapPGErr(err)
	}
	step := orderStep{at: clock.Now.Time.UTC(), zone: clock.Zone}
	if stated == "" {
		return step, nil
	}
	at, err := orgtime.ParseInstant(stated)
	// The database keeps microseconds.
	at = at.UTC().Truncate(time.Microsecond)
	if err != nil || at.After(step.at) || after.Valid && at.Before(after.Time) {
		return orderStep{}, app.ErrInvalid
	}
	step.at = at
	return step, nil
}

// orderReading keeps the meter values of a completion or of a return to
// operation in the history of each meter (BR-MAINT-026, BR-MAINT-034). An asset
// with a meter needs one value, or the reason why nobody could read it
// (BR-METER-022). It answers the state that the history gave to each value.
func (s *Store) orderReading(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, member, asset string, step orderStep, in app.SaveWorkOrderInput) (readings map[string]string, missing any, err error) {
	meters, err := qintel.New(tx).OrderMeters(ctx, qintel.OrderMetersParams{OrgID: scope.OrgID().String(), AssetID: asset, At: pgtype.Timestamptz{Time: step.at, Valid: true}})
	if err != nil {
		return nil, nil, mapPGErr(err)
	}
	values := map[string]*int64{string(meter.Odometer): in.ReadingOdometerM, string(meter.HourMeter): in.ReadingHourS}
	readings = map[string]string{}
	for _, m := range meters {
		value := values[m.Kind]
		if value == nil {
			continue
		}
		delete(values, m.Kind)
		count, err := meter.NewValue(meter.Kind(m.Kind), *value, nil)
		if err != nil {
			return nil, nil, app.ErrInvalid
		}
		id, err := s.NewID()
		if err != nil || s.ServiceMeter == nil {
			return nil, nil, app.ErrUnavailable
		}
		local, err := time.LoadLocation(step.zone)
		if err != nil {
			return nil, nil, app.ErrUnavailable
		}
		_, offset := step.at.In(local).Zone()
		command, err := fleet.NewMeterReadingCommand(fleet.MeterReadingInput{OperationID: in.OperationID, AssetID: asset, MeterID: m.ID, SegmentID: m.SegmentID, ReadingID: id,
			Value: count, Declared: orgtime.Declaration{OccurredAt: step.at, EntryZone: step.zone, DeviceOffsetSeconds: int64(offset)}, Origin: meter.Maintenance, Method: meter.Typed})
		if err != nil {
			return nil, nil, app.ErrInvalid
		}
		stored, _, err := s.ServiceMeter.RecordEmbedded(ctx, tx, scope, fleet.MeterSource{Web: &fleet.FleetActor{AccountID: actor.AccountID, SessionID: actor.SessionID}}, member, command)
		if err != nil {
			return nil, nil, mapFleetErr(err)
		}
		readings[m.Kind] = string(stored.Reading.Snapshot().State)
	}
	for _, unread := range values {
		if unread != nil {
			return nil, nil, ErrMeterRequired
		}
	}
	reason := strings.TrimSpace(in.MissingReadingReason)
	switch {
	case reason != "" && (len(readings) > 0 || utf8.RuneCountInString(reason) > 200):
		return nil, nil, app.ErrInvalid
	case reason != "":
		return readings, reason, nil
	case len(meters) > 0 && len(readings) == 0:
		return nil, nil, ErrReadingRequired
	}
	return readings, nil, nil
}

// mapFleetErr keeps the refusals of a permission and names the others as this
// module does.
func mapFleetErr(err error) error {
	switch {
	case errors.Is(err, meter.ErrInvalid):
		return app.ErrInvalid
	case errors.Is(err, fleet.ErrNotFound):
		return app.ErrConflict
	case errors.Is(err, fleet.ErrOperationReused):
		return app.ErrOperationReused
	case errors.Is(err, fleet.ErrUnauthenticated):
		return app.ErrUnauthenticated
	}
	return err
}

// stepAfter is the last moment that a start follows. A repair that was already
// done is older than its order (BR-MAINT-025).
func stepAfter(created pgtype.Timestamptz, afterFact bool, others ...pgtype.Timestamptz) (after pgtype.Timestamptz) {
	if !afterFact {
		after = created
	}
	for _, other := range others {
		if other.Valid && (!after.Valid || other.Time.After(after.Time)) {
			after = other
		}
	}
	return after
}

// holdAnswer starts the answer of a step that changes only the hold. The step
// moves the revision, so a quote that waits for its decision keeps the proof of
// who selected it (WorkOrderSelectors).
func holdAnswer(ctx context.Context, tx pgx.Tx, org, order, state string, revision int64) (map[string]any, error) {
	out := map[string]any{"work_order_id": order, "revision": revision}
	selectors, err := workOrderSelectors(ctx, tx, org, []string{order})
	if err != nil {
		return nil, err
	}
	if selector := selectors[order]; selector != "" {
		out["state"], out["selector_membership_id"] = state, selector
	}
	return out, nil
}

// startHold takes the asset out of service from a moment (BR-MAINT-033). The
// hold that ended before it joins the past ones, and an open one stays as it is.
func startHold(ctx context.Context, tx pgx.Tx, org, order, state string, at time.Time) error {
	if err := qintel.New(tx).KeepPastHold(ctx, qintel.KeepPastHoldParams{OrgID: org, WorkOrderID: order}); err != nil {
		return mapPGErr(err)
	}
	return mapPGErr(qintel.New(tx).StartHold(ctx, qintel.StartHoldParams{OrgID: org, WorkOrderID: order, State: state, At: pgtype.Timestamptz{Time: at, Valid: true}}))
}
