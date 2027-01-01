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

const (
	// clockAhead admits the reading of a device whose clock runs a little ahead.
	clockAhead = time.Hour
	// maxStaleServices bounds what one list or one run of a company computes.
	maxStaleServices = 1000
)

// serviceState is the state of one open occurrence by the readings that are
// valid now and the local day of its asset (UC-MAINT-02).
type serviceState struct {
	plan.PlanEvalResult
	revision   int64
	today      time.Time
	readingDay *time.Time
	silentDays int
}

func (v serviceState) silent() bool {
	return v.readingDay != nil && plan.Silent(*v.readingDay, v.today, v.silentDays)
}

func wide(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func whole(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

func bigValue(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func dateValue(v *time.Time) pgtype.Date {
	if v == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *v, Valid: true}
}

func localDate(v time.Time, zone *time.Location) time.Time {
	y, m, d := v.In(zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// evaluateService computes the state of an occurrence. It trusts no value of a
// request: the use comes from the meter history of the fleet (BR-MAINT-003),
// and a trigger whose use is not known decides nothing (BR-MAINT-009).
func (s *Store) evaluateService(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, o qintel.OpenServicesRow) (serviceState, error) {
	zone := companyZone(o.Zone)
	out := serviceState{today: o.Today.Time, silentDays: int(o.SilentDays)}
	in := plan.PlanEvalInput{EvalDay: o.Today.Time, Plan: plan.PlanSpec{
		DistanceIntervalM: wide(o.DistanceIntervalM), DistanceLeadM: wide(o.DistanceLeadM), HourIntervalS: wide(o.HourIntervalS), HourLeadS: wide(o.HourLeadS),
		TimeIntervalDays: whole(o.TimeIntervalDays), TimeIntervalMonths: whole(o.TimeIntervalMonths), TimeLeadDays: whole(o.TimeLeadDays),
		BaselineDay: o.ServiceDay.Time, BaselineOdometerM: wide(o.BaselineOdometerM), BaselineHourS: wide(o.BaselineHourS)}}
	if o.DueDay.Valid {
		in.OccurrenceDueDay = &o.DueDay.Time
	}
	unread := false
	for _, trigger := range []struct {
		kind     meter.Kind
		interval *int64
		baseline *int64
		current  **int64
	}{{meter.Odometer, in.Plan.DistanceIntervalM, in.Plan.BaselineOdometerM, &in.CurrentOdoM}, {meter.HourMeter, in.Plan.HourIntervalS, in.Plan.BaselineHourS, &in.CurrentHourS}} {
		if trigger.interval == nil || trigger.baseline == nil {
			continue
		}
		use, last, revision, err := s.useSinceService(ctx, tx, scope, o, trigger.kind, *trigger.baseline, zone)
		if err != nil {
			return out, err
		}
		out.revision += revision
		unread = unread || revision == 0
		if !use.LastDay.IsZero() && (out.readingDay == nil || use.LastDay.Before(*out.readingDay)) {
			out.readingDay = &use.LastDay
		}
		used, known := use.Used()
		if !known {
			continue
		}
		value := *trigger.baseline + used
		*trigger.current = &value
		if trigger.kind != meter.Odometer {
			continue
		}
		// BR-MAINT-012: the use of the 30 days before the last reading.
		in.ReadingDay = &use.LastDay
		y, m, d := last.In(zone).Date()
		recent, err := s.Usage.UsageRangesTx(ctx, tx, scope, o.AssetID, trigger.kind, []fleet.MeterWindow{{From: time.Date(y, m, d-plan.ProjectionMaxDays, 0, 0, 0, 0, zone).UTC(), To: last.Add(time.Microsecond), ObservedOnly: true}})
		if err != nil {
			return out, err
		}
		if recent[0].Known() && recent[0].Start != nil {
			day, start := localDate(recent[0].Start.OccurredAt, zone), value-recent[0].Usage
			in.WindowStartDay, in.WindowStartOdoM = &day, &start
		}
	}
	if unread {
		out.revision = o.MeterRevision
	}
	var err error
	if out.PlanEvalResult, err = plan.Evaluate(in); err != nil {
		return out, app.ErrUnavailable
	}
	return out, nil
}

// useSinceService asks the fleet for the use from the end of the day of the
// service to the last valid reading, whose instant it also returns. Without a
// reading up to that day the history starts at the first one after it.
func (s *Store) useSinceService(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, o qintel.OpenServicesRow, kind meter.Kind, baseline int64, zone *time.Location) (plan.ServiceUsage, time.Time, int64, error) {
	use := plan.ServiceUsage{ServiceDay: o.ServiceDay.Time, Baseline: baseline}
	if s.Usage == nil {
		return use, time.Time{}, 0, app.ErrUnavailable
	}
	to := o.EvaluatedAt.Time.UTC().Add(clockAhead)
	from := o.ServiceEnd.Time.UTC()
	if from.After(to) {
		from = to
	}
	found, err := s.Usage.UsageRangesTx(ctx, tx, scope, o.AssetID, kind, []fleet.MeterWindow{{From: from, To: to}, {From: from, To: to, ObservedOnly: true}, {From: to, To: to}})
	if errors.Is(err, fleet.ErrNotFound) || errors.Is(err, fleet.ErrUnavailable) {
		// Without a meter, or with evidence that is not a valid chain, the use
		// is unknown and never a number.
		return use, time.Time{}, 0, nil
	}
	if err != nil {
		return use, time.Time{}, 0, err
	}
	since, after, last := found[0], found[1], found[2].End
	if last == nil {
		return use, time.Time{}, since.Revision, nil
	}
	use.LastDay = localDate(last.OccurredAt, zone)
	switch {
	case since.Known() && since.Start != nil:
		use.From, use.Moved = since.Start.Value, &since.Usage
	case since.Reason == meter.NoReadingBefore && after.Known() && after.Start != nil:
		use.From, use.Moved = after.Start.Value, &after.Usage
	case since.Reason == meter.NoReadingBefore && after.Reason == meter.NoReadingBefore:
		use.From, use.Moved = last.Value, new(int64)
	}
	return use, last.OccurredAt, since.Revision, nil
}

// refreshService computes and stores the state of the open occurrence of one
// plan. The company is locked before the meters, the order of every writer.
func (s *Store) refreshService(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, planID, cause string) (serviceState, error) {
	db, org := qintel.New(tx), scope.OrgID().String()
	if _, err := db.LockFindingCompany(ctx, org); err != nil {
		return serviceState{}, mapPGErr(err)
	}
	open, err := db.OpenServices(ctx, qintel.OpenServicesParams{OrgID: org, PlanID: planID, StaleOnly: cause == serviceRead, RowLimit: 1})
	if err != nil || len(open) == 0 && cause == serviceRead {
		return serviceState{}, mapPGErr(err)
	}
	if len(open) == 0 {
		return serviceState{}, app.ErrNotFound
	}
	state, err := s.evaluateService(ctx, tx, scope, open[0])
	if err != nil {
		return state, err
	}
	days := pgtype.Int4{}
	if state.DaysToDue != nil {
		days = pgtype.Int4{Int32: int32(*state.DaysToDue), Valid: true}
	}
	return state, mapPGErr(db.StoreServiceState(ctx, qintel.StoreServiceStateParams{OrgID: org, OccurrenceID: open[0].OccurrenceID, Cause: cause, State: string(state.State),
		UsedM: bigValue(state.UsedM), RemainingM: bigValue(state.RemainingM), UsedS: bigValue(state.UsedS), RemainingS: bigValue(state.RemainingS), DaysToDue: days,
		ProjectedDueDay: dateValue(state.ProjectedDueDay), DecidingTrigger: string(state.DecidingTrigger), ReadingRevision: state.revision,
		ReadingDay: dateValue(state.readingDay), EvaluatedDay: dateValue(&state.today), Silent: state.silent()}))
}

// Why a state is stored again.
const (
	serviceCreated = "CREATED"
	serviceAsked   = "ASKED"
	serviceRead    = "READ"
)

// planView is the stored plan; a state that is no longer current is computed
// for the answer and stored by the job (state-model §4, rule 6).
func planView(row qintel.PlansWithServiceRow, now *serviceState) app.PlanView {
	p := app.PlanView{ID: row.ID, AssetID: row.AssetID, Name: row.Name, RebaseRule: row.RebaseRule, Blocking: row.Blocking, State: row.State, Revision: row.Revision,
		OccurrenceID: row.OccurrenceID, OccurrenceRevision: row.OccurrenceRevision, OccurrenceState: row.OccurrenceState,
		DueOdometerM: wide(row.DueOdometerM), DueHourS: wide(row.DueHourS), RemainingM: wide(row.RemainingM), RemainingS: wide(row.RemainingS), DaysToDue: whole(row.DaysToDue),
		DecidingTrigger: row.DecidingTrigger, ReadingRevision: row.ReadingRevision}
	usedM, usedS, evaluated, projected := wide(row.UsedM), wide(row.UsedS), row.EvaluatedDay.Valid, row.ProjectedDueDay
	p.MissingReading = row.ReadingDay.Valid && row.EvaluatedDay.Valid && plan.Silent(row.ReadingDay.Time, row.EvaluatedDay.Time, int(row.SilentDays))
	if now != nil {
		p.OccurrenceState, p.DecidingTrigger, p.ReadingRevision = string(now.State), string(now.DecidingTrigger), now.revision
		p.RemainingM, p.RemainingS, p.DaysToDue = now.RemainingM, now.RemainingS, now.DaysToDue
		usedM, usedS, evaluated, projected, p.MissingReading = now.UsedM, now.UsedS, true, dateValue(now.ProjectedDueDay), now.silent()
	}
	if row.DueDay.Valid {
		p.DueDay = row.DueDay.Time.Format(time.DateOnly)
	}
	if projected.Valid {
		p.ProjectedDueDay = projected.Time.Format(time.DateOnly)
	}
	if evaluated {
		if row.ByDistance && usedM == nil {
			p.InsufficientTriggers = append(p.InsufficientTriggers, string(plan.TriggerDistance))
		}
		if row.ByHours && usedS == nil {
			p.InsufficientTriggers = append(p.InsufficientTriggers, string(plan.TriggerHours))
		}
	}
	return p
}

func (s *Store) plans(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, asset string) ([]app.PlanView, error) {
	db, org := qintel.New(tx), scope.OrgID().String()
	rows, err := db.PlansWithService(ctx, qintel.PlansWithServiceParams{OrgID: org, AssetID: asset})
	if err != nil {
		return nil, err
	}
	stale, err := db.OpenServices(ctx, qintel.OpenServicesParams{OrgID: org, AssetID: asset, StaleOnly: true, RowLimit: maxStaleServices})
	if err != nil {
		return nil, err
	}
	current := make(map[string]*serviceState, len(stale))
	for _, o := range stale {
		state, err := s.evaluateService(ctx, tx, scope, o)
		if err != nil {
			return nil, err
		}
		current[o.OccurrenceID] = &state
	}
	var out []app.PlanView
	for _, row := range rows {
		out = append(out, planView(row, current[row.OccurrenceID]))
	}
	return out, nil
}
