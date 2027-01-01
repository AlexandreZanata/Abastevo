package adapters

import (
	"context"
	"errors"
	"time"

	qintel "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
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
	// at limits the readings to a past moment; zero is now.
	at time.Time
}

// endService closes the occurrence and opens the next one from the values of
// that moment (BR-MAINT-010, BR-MAINT-011). Without a reading in the command
// it is the last valid one of the asset, and the due value only when the asset
// has none.
func (s *Store) endService(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, open openService, end serviceEnd) (map[string]any, error) {
	org := scope.OrgID().String()
	if end.odometerM == nil && open.dueM != nil || end.hourS == nil && open.dueS != nil {
		readings, err := qintel.New(tx).LatestServiceReadings(ctx, qintel.LatestServiceReadingsParams{OrgID: org, AssetID: open.asset, At: pgtype.Timestamptz{Time: end.at, Valid: !end.at.IsZero()}})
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
	target := func(interval, due, done *int64) *int64 {
		if interval == nil || due == nil {
			return nil
		}
		if done == nil {
			done = due
		}
		v := plan.RebaseNextMeter(*due, *done, *interval, rule)
		return &v
	}
	dueM, dueS := target(open.spec.DistanceIntervalM, open.dueM, end.odometerM), target(open.spec.HourIntervalS, open.dueS, end.hourS)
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
	return map[string]any{"closed_occurrence_id": open.id, "closed_state": string(end.state), "next_occurrence_id": next, "next_due_odometer_m": dueM, "next_due_hour_s": dueS}, nil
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
