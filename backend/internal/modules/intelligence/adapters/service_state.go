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
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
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

// dueValue is a due value as it is answered. One that passed before the meter of
// now came in is below zero on its scale, and is answered as zero.
func dueValue(v *int64) *int64 {
	if v == nil || *v >= 0 {
		return v
	}
	return new(int64)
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

// dayOf is the calendar day of a stored date, nil without one.
func dayOf(v pgtype.Date) *time.Time {
	if !v.Valid {
		return nil
	}
	return &v.Time
}

// assetMeters keeps the meters of one asset for its services. A meter is read
// once in the transaction, whatever the number of plans.
type assetMeters struct {
	store *Store
	tx    pgx.Tx
	scope kernel.OrgScope
	asset string
	read  map[meter.Kind]fleet.MeterHistory
}

func (s *Store) metersOf(tx pgx.Tx, scope kernel.OrgScope, asset string) *assetMeters {
	return &assetMeters{store: s, tx: tx, scope: scope, asset: asset, read: map[meter.Kind]fleet.MeterHistory{}}
}

// history is nil without a meter, or with evidence that is not a valid chain:
// the use is then unknown and never a number.
func (m *assetMeters) history(ctx context.Context, kind meter.Kind) (fleet.MeterHistory, error) {
	if h, ok := m.read[kind]; ok {
		return h, nil
	}
	if m.store.Usage == nil {
		return nil, app.ErrUnavailable
	}
	h, err := m.store.Usage.MeterHistoryTx(ctx, m.tx, m.scope, m.asset, kind)
	if errors.Is(err, fleet.ErrNotFound) || errors.Is(err, fleet.ErrUnavailable) {
		h, err = nil, nil
	}
	if err == nil {
		m.read[kind] = h
	}
	return h, err
}

// evaluateService computes the state of an occurrence. It trusts no value of a
// request: the use comes from the meter history of the fleet (BR-MAINT-003),
// and a trigger whose use is not known decides nothing (BR-MAINT-009). While no
// meter changed, the stored use stands and only the calendar moves the state.
func (s *Store) evaluateService(ctx context.Context, meters *assetMeters, o qintel.OpenServicesRow) (serviceState, error) {
	zone := companyZone(o.Zone)
	out := serviceState{today: o.Today.Time, silentDays: int(o.SilentDays)}
	in := plan.PlanEvalInput{EvalDay: o.Today.Time, OccurrenceDueDay: dayOf(o.DueDay), Plan: plan.PlanSpec{
		DistanceIntervalM: wide(o.DistanceIntervalM), DistanceLeadM: wide(o.DistanceLeadM), HourIntervalS: wide(o.HourIntervalS), HourLeadS: wide(o.HourLeadS),
		TimeIntervalDays: whole(o.TimeIntervalDays), TimeIntervalMonths: whole(o.TimeIntervalMonths), TimeLeadDays: whole(o.TimeLeadDays),
		BaselineDay: o.ServiceDay.Time, BaselineOdometerM: wide(o.BaselineOdometerM), BaselineHourS: wide(o.BaselineHourS)}}
	estimate, lastDay := dayOf(o.ProjectedDueDay), o.Today.Time
	if !o.MetersChanged {
		out.revision, out.readingDay = o.ReadingRevision, dayOf(o.ReadingDay)
	}
	unread := false
	for _, trigger := range []struct {
		kind     meter.Kind
		interval *int64
		baseline *int64
		service  *int64
		used     *int64
		current  **int64
	}{{meter.Odometer, in.Plan.DistanceIntervalM, in.Plan.BaselineOdometerM, wide(o.ServiceOdometerM), wide(o.UsedM), &in.CurrentOdoM},
		{meter.HourMeter, in.Plan.HourIntervalS, in.Plan.BaselineHourS, wide(o.ServiceHourS), wide(o.UsedS), &in.CurrentHourS}} {
		if trigger.interval == nil || trigger.baseline == nil {
			continue
		}
		if !o.MetersChanged {
			if trigger.used != nil {
				value := *trigger.baseline + *trigger.used
				*trigger.current = &value
			}
			continue
		}
		history, err := meters.history(ctx, trigger.kind)
		if err != nil {
			return out, err
		}
		since, err := sinceService(history, *trigger.baseline, serviceOn(o.ServiceDay.Time, zone, *trigger.service), o.EvaluatedAt.Time.UTC().Add(clockAhead), zone)
		if err != nil {
			return out, err
		}
		out.revision += since.revision
		unread = unread || since.revision == 0
		if !since.use.LastDay.IsZero() && (out.readingDay == nil || since.use.LastDay.Before(*out.readingDay)) {
			out.readingDay = &since.use.LastDay
		}
		used, known := since.use.Used()
		if !known {
			continue
		}
		value := *trigger.baseline + used
		*trigger.current = &value
		if trigger.kind != meter.Odometer {
			continue
		}
		// BR-MAINT-012: the use of the 30 days before the last reading.
		lastDay = since.use.LastDay
		in.ReadingDay = &lastDay
		y, m, d := since.last.OccurredAt.In(zone).Date()
		recent, err := history.Ranges([]fleet.MeterWindow{{From: time.Date(y, m, d-plan.ProjectionMaxDays, 0, 0, 0, 0, zone).UTC(), To: since.last.OccurredAt.Add(time.Microsecond), ObservedOnly: true}})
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
	if o.MetersChanged {
		estimate = out.ProjectedDueDay
	}
	out.ProjectedDueDay = plan.AnnouncedDay(estimate, lastDay)
	return out, nil
}

// serviceMoment is the local day of a service and the value of one meter at it.
type serviceMoment struct {
	day, start, end time.Time
	value           int64
}

func serviceOn(day time.Time, zone *time.Location, value int64) serviceMoment {
	y, m, d := day.Date()
	return serviceMoment{day: day, value: value, start: time.Date(y, m, d, 0, 0, 0, 0, zone).UTC(), end: time.Date(y, m, d+1, 0, 0, 0, 0, zone).UTC().Add(-time.Microsecond)}
}

// meterSince is what the history of one meter says about the time since a
// service, with its last valid reading.
type meterSince struct {
	use      plan.ServiceUsage
	last     *fleet.MeterUsageAnchor
	revision int64
}

// sinceService measures the use from the end of the day of the service to the
// last valid reading, on the scale of the meter of the service. Without a
// reading up to that day the history starts at the first one after it.
func sinceService(history fleet.MeterHistory, baseline int64, at serviceMoment, to time.Time, zone *time.Location) (meterSince, error) {
	out := meterSince{use: plan.ServiceUsage{ServiceDay: at.day, Baseline: baseline}}
	if history == nil {
		return out, nil
	}
	from := at.end
	if from.After(to) {
		from = to
	}
	found, err := history.Ranges([]fleet.MeterWindow{{From: from, To: to}, {From: from, To: to, ObservedOnly: true}, {From: to, To: to}})
	if err != nil {
		return out, err
	}
	since, after, last := found[0], found[1], found[2].End
	out.last, out.revision = last, since.Revision
	if last == nil {
		return out, nil
	}
	out.use.LastDay = localDate(last.OccurredAt, zone)
	switch {
	case since.Known() && since.Start != nil:
		scale, known, err := scaleOf(history, at, to)
		if err != nil {
			return out, err
		}
		if known {
			out.use.From, out.use.Moved = since.Start.Value+scale, &since.Usage
		}
	case since.Reason == meter.NoReadingBefore && after.Known() && after.Start != nil:
		out.use.From, out.use.Moved = after.Start.Value, &after.Usage
	case since.Reason == meter.NoReadingBefore && after.Reason == meter.NoReadingBefore:
		out.use.From, out.use.Moved = last.Value, new(int64)
	}
	return out, nil
}

// scaleOf is what a value of the end of the day of a service needs to be on the
// scale of the meter of that service, zero unless the meter was replaced or
// reset on that day.
func scaleOf(history fleet.MeterHistory, at serviceMoment, to time.Time) (int64, bool, error) {
	from, until := at.start, at.end
	if until.After(to) {
		until = to
	}
	if from.After(until) {
		from = until
	}
	found, err := history.Ranges([]fleet.MeterWindow{{From: from, To: until}, {From: from, To: until, ObservedOnly: true}})
	if err != nil {
		return 0, false, err
	}
	use := found[0]
	if use.Start == nil {
		// The first meter of the asset entered on that day.
		use = found[1]
	}
	if use.Start == nil || use.End == nil {
		return 0, true, nil
	}
	day := plan.MeterDay{Before: use.Start.Value, After: use.End.Value}
	if use.Known() {
		day.Moved = &use.Usage
	}
	scale, known := day.Scale(at.value)
	return scale, known, nil
}

// refreshService computes and stores the state of the open occurrence of one
// plan. The company is locked before the meters, the order of every writer. A
// person who asks for it has the meters read again.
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
	open[0].MetersChanged = open[0].MetersChanged || cause != serviceRead
	state, err := s.evaluateService(ctx, s.metersOf(tx, scope, open[0].AssetID), open[0])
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
		DueOdometerM: dueValue(wide(row.DueOdometerM)), DueHourS: dueValue(wide(row.DueHourS)), RemainingM: wide(row.RemainingM), RemainingS: wide(row.RemainingS), DaysToDue: whole(row.DaysToDue),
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
	// An earlier server kept estimates of any year.
	if day := plan.AnnouncedDay(dayOf(projected), time.Now().UTC()); day != nil {
		p.ProjectedDueDay = day.Format(time.DateOnly)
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

// plans lists the plans with the state of today. When meters changed and nothing
// was read for the list, it answers only the services to read first.
func (s *Store) plans(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, asset string, read map[string]*serviceState) ([]app.PlanView, []qintel.OpenServicesRow, error) {
	db, org := qintel.New(tx), scope.OrgID().String()
	stale, err := db.OpenServices(ctx, qintel.OpenServicesParams{OrgID: org, AssetID: asset, StaleOnly: true, RowLimit: maxStaleServices})
	if err != nil {
		return nil, nil, err
	}
	current := make(map[string]*serviceState, len(stale))
	var unread []qintel.OpenServicesRow
	for _, o := range stale {
		if state := read[o.OccurrenceID]; state != nil {
			current[o.OccurrenceID] = state
			continue
		}
		if o.MetersChanged && read == nil {
			unread = append(unread, o)
			continue
		}
		state, err := s.evaluateService(ctx, s.metersOf(tx, scope, o.AssetID), o)
		if err != nil {
			return nil, nil, err
		}
		current[o.OccurrenceID] = &state
	}
	if len(unread) > 0 {
		return nil, unread, nil
	}
	rows, err := db.PlansWithService(ctx, qintel.PlansWithServiceParams{OrgID: org, AssetID: asset})
	if err != nil {
		return nil, nil, err
	}
	var out []app.PlanView
	for _, row := range rows {
		out = append(out, planView(row, current[row.OccurrenceID]))
	}
	return out, nil, nil
}

// readServices reads the meters of some services, asset by asset. It holds no
// lock of the company, and the one of each meter only while it is read.
func (s *Store) readServices(ctx context.Context, scope kernel.OrgScope, open []qintel.OpenServicesRow) (map[string]*serviceState, error) {
	states := make(map[string]*serviceState, len(open))
	for first := 0; first < len(open); {
		next := first + 1
		for next < len(open) && open[next].AssetID == open[first].AssetID {
			next++
		}
		err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
			meters := s.metersOf(tx, scope, open[first].AssetID)
			for _, o := range open[first:next] {
				state, err := s.evaluateService(ctx, meters, o)
				if err != nil {
					return err
				}
				states[o.OccurrenceID] = &state
			}
			return nil
		})
		if err != nil {
			return nil, mapPGErr(err)
		}
		first = next
	}
	return states, nil
}
