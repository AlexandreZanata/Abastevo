// Package plan implements pure maintenance plan trigger computation, work-order
// line reconciliation, unavailability window merging, and expiry evaluation
// (EMP-MAINT-001, EMP-MAINT-002, EMP-MAINT-004..007, BR-MAINT-001..046, VAL-31).
package plan

import (
	"errors"
	"math"
	"math/big"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidInput    = errors.New("maintenance: validation failed")
	ErrStateTransition = errors.New("maintenance: transition not allowed")
	ErrSelfApproval    = errors.New("maintenance: requester or selector cannot review")
	ErrOverrunDenied   = errors.New("maintenance: overrun exceeds approved ceiling")
	ErrHoldOpen        = errors.New("maintenance: asset hold is still open")
	ErrQuoteExpired    = errors.New("maintenance: selected quote has expired")
	ErrInvoiceRequired = errors.New("maintenance: supplier invoice required before closing")
)

type DueState string

const (
	StateUpcoming DueState = "UPCOMING"
	StateDue      DueState = "DUE"
	StateOverdue  DueState = "OVERDUE"
	StateDone     DueState = "DONE"
	StateSkipped  DueState = "SKIPPED"
)

func severity(s DueState) int {
	switch s {
	case StateOverdue:
		return 3
	case StateDue:
		return 2
	case StateUpcoming:
		return 1
	default:
		return 0
	}
}

type TriggerKind string

const (
	TriggerNone     TriggerKind = "NONE"
	TriggerDistance TriggerKind = "DISTANCE"
	TriggerHours    TriggerKind = "HOURS"
	TriggerTime     TriggerKind = "TIME"
)

type RebaseRule string

const (
	RebaseActual    RebaseRule = "ACTUAL"
	RebaseScheduled RebaseRule = "SCHEDULED"
)

// A projection needs valid readings at least 7 days apart inside the 30 days
// before the last one (BR-MAINT-012).
const (
	ProjectionMinDays = 7
	ProjectionMaxDays = 30
)

// ProjectionAheadDays is how far after its reading an estimate is still shown,
// the longest interval that a plan may have by time.
const ProjectionAheadDays = 3650

type PlanSpec struct {
	DistanceIntervalM  *int64
	DistanceLeadM      *int64
	HourIntervalS      *int64
	HourLeadS          *int64
	TimeIntervalDays   *int
	TimeIntervalMonths *int
	TimeLeadDays       *int
	BaselineDay        time.Time
	BaselineOdometerM  *int64
	BaselineHourS      *int64
	Rebase             RebaseRule
}

type PlanEvalInput struct {
	Plan    PlanSpec
	EvalDay time.Time
	// A recomputation honors the current occurrence, even after a rebase.
	OccurrenceDueDay *time.Time
	CurrentOdoM      *int64
	CurrentHourS     *int64
	// ReadingDay is the day of the last reading, from which a projection counts
	// (BR-MAINT-012); without it, EvalDay is that day.
	ReadingDay      *time.Time
	WindowStartDay  *time.Time
	WindowStartOdoM *int64
}

type PlanEvalResult struct {
	State           DueState
	DecidingTrigger TriggerKind
	UsedM           *int64
	RemainingM      *int64
	UsedS           *int64
	RemainingS      *int64
	DueDay          *time.Time
	DaysToDue       *int
	ProjectedDueDay *time.Time
}

func (s PlanSpec) Validate() error {
	hasTrigger := s.DistanceIntervalM != nil || s.HourIntervalS != nil || s.TimeIntervalDays != nil || s.TimeIntervalMonths != nil
	if !hasTrigger || s.BaselineDay.IsZero() {
		return ErrInvalidInput
	}
	if s.DistanceIntervalM != nil {
		if s.DistanceLeadM == nil || *s.DistanceIntervalM <= 0 || *s.DistanceLeadM <= 0 || *s.DistanceLeadM > *s.DistanceIntervalM {
			return ErrInvalidInput
		}
		if s.BaselineOdometerM == nil {
			return ErrInvalidInput
		}
	}
	if s.HourIntervalS != nil {
		if s.HourLeadS == nil || *s.HourIntervalS <= 0 || *s.HourLeadS <= 0 || *s.HourLeadS > *s.HourIntervalS {
			return ErrInvalidInput
		}
		if s.BaselineHourS == nil {
			return ErrInvalidInput
		}
	}
	if (s.TimeIntervalDays != nil || s.TimeIntervalMonths != nil) && (s.TimeLeadDays == nil || *s.TimeLeadDays <= 0) {
		return ErrInvalidInput
	}
	return nil
}

func AddIntervalDay(base time.Time, months *int, days *int) time.Time {
	d := time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, time.UTC)
	if months != nil && *months > 0 {
		end := time.Date(d.Year(), d.Month()+time.Month(*months)+1, 0, 0, 0, 0, 0, time.UTC)
		d = time.Date(end.Year(), end.Month(), min(d.Day(), end.Day()), 0, 0, 0, 0, time.UTC)
	}
	if days != nil && *days > 0 {
		d = d.AddDate(0, 0, *days)
	}
	return d
}

// Evaluate computes the earliest trigger across distance, hours, and calendar time.
func Evaluate(in PlanEvalInput) (PlanEvalResult, error) {
	if err := in.Plan.Validate(); err != nil || in.EvalDay.IsZero() {
		return PlanEvalResult{}, ErrInvalidInput
	}
	out := PlanEvalResult{State: StateUpcoming, DecidingTrigger: TriggerNone}
	evalDate := time.Date(in.EvalDay.Year(), in.EvalDay.Month(), in.EvalDay.Day(), 0, 0, 0, 0, time.UTC)

	advance := func(st DueState, trig TriggerKind) {
		if severity(st) > severity(out.State) {
			out.State = st
			if st == StateUpcoming {
				out.DecidingTrigger = TriggerNone
			} else {
				out.DecidingTrigger = trig
			}
		}
	}

	if in.Plan.DistanceIntervalM != nil && in.CurrentOdoM != nil && in.Plan.BaselineOdometerM != nil {
		used := *in.CurrentOdoM - *in.Plan.BaselineOdometerM
		rem := *in.Plan.DistanceIntervalM - used
		out.UsedM = &used
		out.RemainingM = &rem
		st := StateUpcoming
		if used > *in.Plan.DistanceIntervalM {
			st = StateOverdue
		} else if rem <= *in.Plan.DistanceLeadM {
			st = StateDue
		}
		advance(st, TriggerDistance)
		if rem > 0 && in.WindowStartDay != nil && in.WindowStartOdoM != nil {
			winDate, readDate := time.Date(in.WindowStartDay.Year(), in.WindowStartDay.Month(), in.WindowStartDay.Day(), 0, 0, 0, 0, time.UTC), evalDate
			if in.ReadingDay != nil {
				readDate = time.Date(in.ReadingDay.Year(), in.ReadingDay.Month(), in.ReadingDay.Day(), 0, 0, 0, 0, time.UTC)
			}
			elapsedDays := int64(readDate.Sub(winDate) / (24 * time.Hour))
			winUsage := *in.CurrentOdoM - *in.WindowStartOdoM
			if elapsedDays >= ProjectionMinDays && elapsedDays <= ProjectionMaxDays && winUsage > 0 {
				num := new(big.Int).Mul(big.NewInt(rem), big.NewInt(elapsedDays))
				den := big.NewInt(winUsage)
				ceilDays := new(big.Int).Add(num, new(big.Int).Sub(den, big.NewInt(1)))
				ceilDays.Quo(ceilDays, den)
				if ceilDays.IsInt64() {
					proj := readDate.AddDate(0, 0, int(ceilDays.Int64()))
					out.ProjectedDueDay = &proj
				}
			}
		}
	}

	if in.Plan.HourIntervalS != nil && in.CurrentHourS != nil && in.Plan.BaselineHourS != nil {
		used := *in.CurrentHourS - *in.Plan.BaselineHourS
		rem := *in.Plan.HourIntervalS - used
		out.UsedS = &used
		out.RemainingS = &rem
		st := StateUpcoming
		if used > *in.Plan.HourIntervalS {
			st = StateOverdue
		} else if rem <= *in.Plan.HourLeadS {
			st = StateDue
		}
		advance(st, TriggerHours)
	}

	if in.Plan.TimeIntervalDays != nil || in.Plan.TimeIntervalMonths != nil {
		due := AddIntervalDay(in.Plan.BaselineDay, in.Plan.TimeIntervalMonths, in.Plan.TimeIntervalDays)
		if in.OccurrenceDueDay != nil {
			due = *in.OccurrenceDueDay
		}
		out.DueDay = &due
		daysToDue := int(due.Sub(evalDate) / (24 * time.Hour))
		out.DaysToDue = &daysToDue
		st := StateUpcoming
		if daysToDue < 0 {
			st = StateOverdue
		} else if daysToDue <= *in.Plan.TimeLeadDays {
			st = StateDue
		}
		advance(st, TriggerTime)
	}

	return out, nil
}

// AnnouncedDay is the estimate that a company sees. An asset that hardly moves
// would reach its service after centuries, which announces nothing (BR-MAINT-012).
func AnnouncedDay(estimate *time.Time, reading time.Time) *time.Time {
	if estimate == nil || estimate.After(reading.AddDate(0, 0, ProjectionAheadDays)) {
		return nil
	}
	return estimate
}

// RebaseNextMeter returns the next due value under ACTUAL vs SCHEDULED rebase
// (BR-MAINT-010). Both values are on the scale of the meter at the service.
func RebaseNextMeter(scheduledDue, completedMeter, interval int64, rule RebaseRule) int64 {
	if rule == RebaseScheduled {
		return scheduledDue + interval
	}
	return completedMeter + interval
}

type LineKind string

const (
	LinePart    LineKind = "PART"
	LineService LineKind = "SERVICE"
	LineLabor   LineKind = "LABOR"
)

type WorkOrderLine struct {
	Kind           LineKind
	QuantityMilli  int64 // parts/service milli-units OR labor seconds
	UnitPriceMilli int64 // milli-BRL per unit or per hour
	// InvoicedCents is the line total that the invoice states. It is the total
	// of the line; without it the total is the computed one (BR-MAINT-020).
	InvoicedCents *int64
	// IssuedStock marks a line valued against the locked inventory. The
	// displayed average price has lower precision than the actual cost.
	IssuedStock bool
}

// expectedCents is the quantity at its price, half up (BR-MONEY-005).
func (l WorkOrderLine) expectedCents() (int64, error) {
	if l.IssuedStock {
		if l.Kind != LinePart || l.InvoicedCents == nil {
			return 0, ErrInvalidInput
		}
		return *l.InvoicedCents, nil
	}
	if l.QuantityMilli <= 0 || l.UnitPriceMilli > math.MaxInt64/l.QuantityMilli {
		return 0, ErrInvalidInput
	}
	switch l.Kind {
	case LinePart, LineService:
		return roundHalfUp(l.QuantityMilli*l.UnitPriceMilli, 10000), nil
	case LineLabor:
		return roundHalfUp(l.QuantityMilli*l.UnitPriceMilli, 36000), nil
	default:
		return 0, ErrInvalidInput
	}
}

// mismatched is the tolerance of BR-MONEY-005: one centavo is rounding.
func mismatched(a, b int64) bool { return a-b > 1 || b-a > 1 }

type WorkOrderReconciliation struct {
	PartsCentavos      int64
	ServiceCentavos    int64
	SumCentavos        int64
	OverrunCeiling     int64
	ArithmeticMismatch bool
	OverrunExceeded    bool
}

func roundHalfUp(num, den int64) int64 {
	bNum := big.NewInt(num)
	bDen := big.NewInt(den)
	half := new(big.Int).Rsh(bDen, 1)
	return new(big.Int).Quo(new(big.Int).Add(bNum, half), bDen).Int64()
}

// EvaluateWorkOrder reconciles executed parts/service/labor lines, discount, paid total,
// and overrun tolerance (BR-MAINT-020, BR-MAINT-027, maintenance.md Example 3).
func EvaluateWorkOrder(lines []WorkOrderLine, approvedCents int64, tolerancePct int, discountCents, paidCents int64) (WorkOrderReconciliation, error) {
	if approvedCents < 0 || tolerancePct < 0 || tolerancePct > 100 || discountCents < 0 || paidCents < 0 {
		return WorkOrderReconciliation{}, ErrInvalidInput
	}
	var partsCents, serviceCents int64
	lineMismatch := false
	for _, l := range lines {
		if l.QuantityMilli <= 0 || l.UnitPriceMilli < 0 || l.InvoicedCents != nil && *l.InvoicedCents < 0 {
			return WorkOrderReconciliation{}, ErrInvalidInput
		}
		total, err := l.expectedCents()
		if err != nil {
			return WorkOrderReconciliation{}, err
		}
		if l.InvoicedCents != nil {
			lineMismatch = lineMismatch || mismatched(*l.InvoicedCents, total)
			total = *l.InvoicedCents
		}
		if total > math.MaxInt64-partsCents-serviceCents {
			return WorkOrderReconciliation{}, ErrInvalidInput
		}
		if l.Kind == LinePart {
			partsCents += total
		} else {
			serviceCents += total
		}
	}
	sumCents := partsCents + serviceCents
	// Divide first to keep even a large, representable ceiling exact.
	pct := int64(tolerancePct)
	extra := approvedCents/100*pct + approvedCents%100*pct/100
	if extra > math.MaxInt64-approvedCents || discountCents > math.MaxInt64-paidCents {
		return WorkOrderReconciliation{}, ErrInvalidInput
	}
	ceiling := approvedCents + extra
	return WorkOrderReconciliation{
		PartsCentavos:      partsCents,
		ServiceCentavos:    serviceCents,
		SumCentavos:        sumCents,
		OverrunCeiling:     ceiling,
		ArithmeticMismatch: lineMismatch || mismatched(paidCents+discountCents, sumCents),
		OverrunExceeded:    paidCents > ceiling,
	}, nil
}

type WorkOrderState string

const (
	WOStateDraft       WorkOrderState = "DRAFT"
	WOStateRequested   WorkOrderState = "REQUESTED"
	WOStateQuoted      WorkOrderState = "QUOTED"
	WOStateApproved    WorkOrderState = "APPROVED"
	WOStateScheduled   WorkOrderState = "SCHEDULED"
	WOStateInExecution WorkOrderState = "IN_EXECUTION"
	WOStateCompleted   WorkOrderState = "COMPLETED"
	WOStateClosed      WorkOrderState = "CLOSED"
	WOStateRejected    WorkOrderState = "REJECTED"
	WOStateCancelled   WorkOrderState = "CANCELLED"
)

var allowedWOTransitions = map[WorkOrderState][]WorkOrderState{
	WOStateDraft:       {WOStateRequested, WOStateCancelled},
	WOStateRequested:   {WOStateQuoted, WOStateApproved, WOStateRejected, WOStateCancelled},
	WOStateQuoted:      {WOStateQuoted, WOStateApproved, WOStateRejected, WOStateCancelled},
	WOStateApproved:    {WOStateScheduled, WOStateInExecution, WOStateCancelled},
	WOStateScheduled:   {WOStateApproved, WOStateInExecution, WOStateCancelled},
	WOStateInExecution: {WOStateCompleted},
	WOStateCompleted:   {WOStateInExecution, WOStateClosed},
}

func CanTransitionWorkOrder(from, to WorkOrderState) bool {
	for _, allowed := range allowedWOTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// ValidateReview checks separation of duties on work order approvals (BR-REV-003).
func ValidateReview(requesterID, reviewerID string, quoteValidUntil *time.Time, now time.Time) error {
	if strings.TrimSpace(reviewerID) == "" || requesterID == reviewerID {
		return ErrSelfApproval
	}
	if quoteValidUntil != nil {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		valid := time.Date(quoteValidUntil.Year(), quoteValidUntil.Month(), quoteValidUntil.Day(), 0, 0, 0, 0, time.UTC)
		if today.After(valid) {
			return ErrQuoteExpired
		}
	}
	return nil
}

type HoldWindow struct {
	Start time.Time
	End   time.Time
}

// UnavailableSeconds merges overlapping maintenance hold intervals so each second
// of unavailability counts at most once (BR-MAINT-032).
func UnavailableSeconds(windows []HoldWindow, periodStart, periodEnd time.Time) int64 {
	if !periodEnd.After(periodStart) || len(windows) == 0 {
		return 0
	}
	var clipped []HoldWindow
	for _, w := range windows {
		s := w.Start
		if s.Before(periodStart) {
			s = periodStart
		}
		e := w.End
		if e.After(periodEnd) {
			e = periodEnd
		}
		if e.After(s) {
			clipped = append(clipped, HoldWindow{Start: s, End: e})
		}
	}
	if len(clipped) == 0 {
		return 0
	}
	sort.Slice(clipped, func(i, j int) bool {
		return clipped[i].Start.Before(clipped[j].Start)
	})
	total := int64(0)
	cur := clipped[0]
	for _, next := range clipped[1:] {
		if !next.Start.After(cur.End) {
			if next.End.After(cur.End) {
				cur.End = next.End
			}
		} else {
			total += int64(cur.End.Sub(cur.Start) / time.Second)
			cur = next
		}
	}
	total += int64(cur.End.Sub(cur.Start) / time.Second)
	return total
}

// InServiceSeconds is how long one asset was in service inside the period and,
// of that time, how long it was stopped. A stop outside its service counts
// nowhere, and overlapping stops count once (BR-MAINT-032, BR-MAINT-035).
func InServiceSeconds(service, stops []HoldWindow, periodStart, periodEnd time.Time) (active, stopped int64) {
	var both []HoldWindow
	for _, s := range service {
		for _, h := range stops {
			w := s
			if h.Start.After(w.Start) {
				w.Start = h.Start
			}
			if h.End.Before(w.End) {
				w.End = h.End
			}
			both = append(both, w)
		}
	}
	return UnavailableSeconds(service, periodStart, periodEnd), UnavailableSeconds(both, periodStart, periodEnd)
}

// EvaluateCompliance evaluates expiry state for asset documents or driver licences (BR-MAINT-038).
func EvaluateCompliance(expiryDay, evalDay time.Time, leadDays int) (DueState, int) {
	exp := time.Date(expiryDay.Year(), expiryDay.Month(), expiryDay.Day(), 0, 0, 0, 0, time.UTC)
	ev := time.Date(evalDay.Year(), evalDay.Month(), evalDay.Day(), 0, 0, 0, 0, time.UTC)
	daysLeft := int(exp.Sub(ev) / (24 * time.Hour))
	switch {
	case daysLeft < 0:
		return StateOverdue, daysLeft
	case daysLeft <= leadDays:
		return StateDue, daysLeft
	default:
		return StateUpcoming, daysLeft
	}
}
