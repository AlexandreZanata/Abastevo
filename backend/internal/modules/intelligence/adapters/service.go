package adapters

import (
	"context"
	"errors"
	"time"

	qintel "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/plan"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// openService is the one open occurrence of a plan (BR-MAINT-006), locked, with
// the plan that it serves.
type openService struct {
	plan, id, asset string
	revision        int64
	sequence        int
	spec            plan.PlanSpec
	dueM, dueS      *int64
	dueDay          *time.Time
}

func lockService(ctx context.Context, tx pgx.Tx, org, planID string) (openService, error) {
	o := openService{plan: planID}
	var state string
	// The company before its services, the order of every other writer.
	if _, err := qintel.New(tx).LockFindingCompany(ctx, org); err != nil {
		return o, err
	}
	err := tx.QueryRow(ctx, qintel.LockServiceOccurrence, org, planID).
		Scan(&o.asset, &o.spec.DistanceIntervalM, &o.spec.DistanceLeadM, &o.spec.HourIntervalS, &o.spec.HourLeadS,
			&o.spec.TimeIntervalDays, &o.spec.TimeIntervalMonths, &o.spec.TimeLeadDays, &o.spec.BaselineDay, &o.spec.BaselineOdometerM, &o.spec.BaselineHourS, &o.spec.Rebase,
			&o.id, &o.sequence, &state, &o.dueM, &o.dueS, &o.revision, &o.dueDay)
	return o, err
}

// serviceEnd is the moment at which a service was done or skipped.
type serviceEnd struct {
	state            plan.DueState
	day              time.Time
	odometerM, hourS *int64
	reason           string
	// at is the moment of the service; zero is the end of the day, or now.
	at time.Time
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// scheduledDue is the due value of the occurrence on the scale of the meter that
// the asset had at the service which ends it: a replaced or reset meter moves
// the value, and the schedule stays (BR-MAINT-003). It is unknown after a gap.
func scheduledDue(history fleet.MeterHistory, open qintel.OpenServicesRow, service, due int64, day, now time.Time, done int64) (int64, bool, error) {
	zone := companyZone(open.Zone)
	end := serviceOn(day, zone, done)
	to := earlier(end.end, now)
	since, err := sinceService(history, due, serviceOn(open.ServiceDay.Time, zone, service), to, zone)
	if err != nil || since.last == nil {
		return due, true, err
	}
	carried, known := since.use.Carried(due, since.last.Value)
	if !known {
		return 0, false, nil
	}
	scale, known, err := scaleOf(history, end, to)
	return carried + scale, known, err
}

// endService closes the occurrence and opens the next one from the values of
// that moment (BR-MAINT-010, BR-MAINT-011). Without a reading in the command
// it is the last valid one of the asset by then, and the due value only when the
// asset has none.
func (s *Store) endService(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, open openService, end serviceEnd) (map[string]any, error) {
	org := scope.OrgID().String()
	before, err := qintel.New(tx).OpenServices(ctx, qintel.OpenServicesParams{OrgID: org, PlanID: open.plan, RowLimit: 1})
	if err != nil {
		return nil, err
	}
	if len(before) == 0 {
		return nil, app.ErrNotFound
	}
	last := before[0].EvaluatedAt.Time.UTC().Add(clockAhead)
	if end.odometerM == nil && open.dueM != nil || end.hourS == nil && open.dueS != nil {
		at := end.at
		if at.IsZero() {
			at = earlier(serviceOn(end.day, companyZone(before[0].Zone), 0).end, last)
		}
		readings, err := qintel.New(tx).LatestServiceReadings(ctx, qintel.LatestServiceReadingsParams{OrgID: org, AssetID: open.asset, At: pgtype.Timestamptz{Time: at, Valid: true}})
		if err != nil {
			return nil, err
		}
		for _, r := range readings {
			switch {
			case r.Kind == "ODOMETER" && end.odometerM == nil:
				end.odometerM = &r.Value
			case r.Kind == "HOUR_METER" && end.hourS == nil:
				end.hourS = &r.Value
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE org_maintenance_occurrences
		SET state=$3, completed_day=$4, completed_odometer_m=$5, completed_hour_s=$6, skip_reason=$7, revision=revision+1, updated_at=clock_timestamp()
		WHERE org_id=$1::uuid AND id=$2::uuid`,
		org, open.id, string(end.state), end.day, end.odometerM, end.hourS, end.reason); err != nil {
		return nil, mapPGErr(err)
	}
	next, err := s.NewID()
	if err != nil {
		return nil, err
	}
	rule, from := open.spec.Rebase, end.day
	if end.state == plan.StateSkipped {
		rule = plan.RebaseActual
	} else if rule == plan.RebaseScheduled && open.dueDay != nil {
		from = *open.dueDay
	}
	meters := s.metersOf(tx, scope, open.asset)
	target := func(kind meter.Kind, interval, due, service, done *int64) (*int64, error) {
		if interval == nil || due == nil {
			return nil, nil
		}
		if done == nil {
			done = due
		}
		scheduled, rule := *due, rule
		if rule == plan.RebaseScheduled {
			history, err := meters.history(ctx, kind)
			if err != nil {
				return nil, err
			}
			var known bool
			if scheduled, known, err = scheduledDue(history, before[0], *service, *due, end.day, last, *done); err != nil {
				return nil, err
			}
			if !known {
				// The due value has no place on the new meter, so the next
				// interval starts at the service itself.
				rule = plan.RebaseActual
			}
		}
		v := plan.RebaseNextMeter(scheduled, *done, *interval, rule)
		return &v, nil
	}
	dueM, err := target(meter.Odometer, open.spec.DistanceIntervalM, open.dueM, wide(before[0].ServiceOdometerM), end.odometerM)
	if err != nil {
		return nil, err
	}
	dueS, err := target(meter.HourMeter, open.spec.HourIntervalS, open.dueS, wide(before[0].ServiceHourS), end.hourS)
	if err != nil {
		return nil, err
	}
	var dueDay *time.Time
	if open.spec.TimeIntervalDays != nil || open.spec.TimeIntervalMonths != nil {
		d := plan.AddIntervalDay(from, open.spec.TimeIntervalMonths, open.spec.TimeIntervalDays)
		dueDay = &d
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO org_maintenance_occurrences(org_id,id,plan_id,asset_id,sequence,state,due_odometer_m,due_hour_s,due_day)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,'UPCOMING',$6,$7,$8)`,
		org, next, open.plan, open.asset, open.sequence+1, dueM, dueS, dueDay); err != nil {
		return nil, mapPGErr(err)
	}
	if _, err := s.refreshService(ctx, tx, scope, open.plan, serviceCreated); err != nil {
		return nil, err
	}
	return map[string]any{"closed_occurrence_id": open.id, "closed_state": string(end.state), "next_occurrence_id": next, "next_due_odometer_m": dueValue(dueM), "next_due_hour_s": dueValue(dueS)}, nil
}

// endServiceOfOrder closes the service that a completed work order did, on the
// day of the asset. A service that already ended stays as it is, so an order
// that goes back for rework opens no other one.
func (s *Store) endServiceOfOrder(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, asset, occurrence string, at time.Time) error {
	org := scope.OrgID().String()
	planID, err := qintel.New(tx).PlanOfAssetService(ctx, qintel.PlanOfAssetServiceParams{OrgID: org, AssetID: asset, OccurrenceID: occurrence})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	open, err := lockService(ctx, tx, org, planID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && open.id != occurrence {
		return nil
	}
	if err != nil {
		return err
	}
	unit, _, err := assetPlace(ctx, tx, org, asset, at)
	if err != nil {
		return err
	}
	raw, _, err := localDay(ctx, tx, org, unit, at)
	if err != nil {
		return err
	}
	day, err := parseDay(raw)
	if err != nil {
		return err
	}
	_, err = s.endService(ctx, tx, scope, open, serviceEnd{state: plan.StateDone, day: day, at: at})
	return err
}
