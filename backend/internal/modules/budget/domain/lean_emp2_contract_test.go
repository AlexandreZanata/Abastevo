package domain_test

import (
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Budget.lean. A day is a day of November 2026.
type emp2Line struct{ First, Last, Unit, Limit int }

type emp2Expense struct {
	ID, Fueling, Org, Day, Unit, Amount int
	Review                              expense.ReviewState
}

type emp2Hold struct {
	ID, Org, Day, Unit, Amount, UsedBy int
	Stage                              budget.HoldState
}

func emp2Day(n int) time.Time { return time.Date(2026, 11, n, 12, 0, 0, 0, time.UTC) }

func emp2Tags(t *testing.T, org, unit int) budget.Tags {
	t.Helper()
	if unit == 0 {
		return budget.Tags{}
	}
	return must(budget.NewTags(scope(t, org), target(t, scope(t, org), budget.DimensionUnit, 700+unit)))
}

func (l emp2Line) line(t *testing.T) budget.Line {
	t.Helper()
	s, limit := scope(t, 1), strconv.Itoa(l.Limit)
	dimension := must(budget.NewDimension(s, budget.DimensionOrganization, nil, nil))
	if l.Unit != 0 {
		unit := target(t, s, budget.DimensionUnit, 700+l.Unit)
		dimension = must(budget.NewDimension(s, budget.DimensionUnit, &unit, nil))
	}
	return must(budget.NewLine(s, budget.LineInput{Reference: must(budget.NewLineRef(s, uuid(101))),
		Start: emp2Day(l.First).Format(time.DateOnly), End: emp2Day(l.Last).Format(time.DateOnly), Dimension: dimension, Limit: &limit}))
}

func (x emp2Expense) consumption(t *testing.T) budget.Consumption {
	t.Helper()
	s, amount := scope(t, x.Org), strconv.Itoa(x.Amount)
	origin := must(expense.NewOrigin(s, expense.KindDirect, nil))
	if x.Fueling != 0 {
		source := must(expense.NewSourceRef(s, uuid(300+x.Fueling)))
		origin = must(expense.NewOrigin(s, expense.KindFueling, &source))
	}
	cost := must(expense.NewExpense(s, expense.ExpenseInput{Reference: must(expense.NewExpenseRef(s, uuid(x.ID))), Origin: origin,
		Category: must(expense.ParseCategory("FUEL")), Amounts: must(expense.NewAmounts(&amount, &amount)),
		Competence: &orgtime.Declaration{OccurredAt: emp2Day(x.Day), EntryZone: "UTC"}, Zones: saoPaulo}))
	return budget.Consumption{Entry: expense.Entry{Expense: cost, State: x.Review}, Tags: emp2Tags(t, x.Org, x.Unit)}
}

func (h emp2Hold) hold(t *testing.T) budget.Hold {
	t.Helper()
	s, amount := scope(t, h.Org), strconv.Itoa(h.Amount)
	in := budget.HoldInput{Reference: must(budget.NewHoldRef(s, uuid(200+h.ID))), Line: must(budget.NewLineRef(s, uuid(101))),
		Amount: &amount, ReservedAt: emp2Day(h.Day), Zones: saoPaulo, Category: "FUEL", Tags: emp2Tags(t, h.Org, h.Unit), State: h.Stage}
	if h.UsedBy != 0 {
		ref := must(expense.NewExpenseRef(s, uuid(h.UsedBy)))
		in.ConsumedBy = &ref
	}
	return must(budget.NewHold(s, in))
}

func emp2Refusal(err error) string {
	for code, known := range map[string]error{"INVALID": budget.ErrInvalid, "SCOPE": budget.ErrScope,
		"OUT_OF_PERIOD": budget.ErrOutOfPeriod, "DIMENSION_MISMATCH": budget.ErrDimension, "DUPLICATE": budget.ErrDuplicate,
		"NOT_APPROVED": budget.ErrNotApproved, "HOLD_NOT_ACTIVE": budget.ErrHoldNotActive, "STALE_AVAILABLE": budget.ErrStaleAvailable} {
		if errors.Is(err, known) {
			return code
		}
	}
	return fmt.Sprint(err)
}

func TestLeanEmp2BudgetCapacity(t *testing.T) {
	defer recoverFatal(t)
	type in struct {
		Line     emp2Line
		Expenses []emp2Expense
		Holds    []emp2Hold
		Claims   []string
	}
	type out struct {
		Refused                         string
		Available, Spent, Pending, Held int64
		Claims                          []string
	}
	leancontract.Replay(t, "emp2/budget-capacity", func(c in) out {
		got := out{Claims: []string{}}
		var spent []budget.Consumption
		var holds []budget.Hold
		for _, x := range c.Expenses {
			spent = append(spent, x.consumption(t))
		}
		for _, h := range c.Holds {
			holds = append(holds, h.hold(t))
		}
		capacity, err := budget.ComputeCapacity(scope(t, 1), c.Line.line(t), spent, holds)
		if err != nil {
			got.Refused = emp2Refusal(err)
			return got
		}
		got.Available, got.Spent = capacity.AvailableCentavos().Int64(), capacity.ConsumedCentavos().Int64()
		got.Pending, got.Held = capacity.PendingCentavos().Int64(), capacity.HeldCentavos().Int64()
		if capacity.OverCommitted() != (got.Available < 0) {
			t.Errorf("%+v: over-commitment is not reported", c)
		}
		for _, claim := range c.Claims {
			said := "CURRENT"
			if err := capacity.Reconcile(claim); err != nil {
				said = emp2Refusal(err)
			}
			got.Claims = append(got.Claims, said)
		}
		return got
	})
}

// Like the store, the test derives the capacity again before every decision and keeps what was accepted.
func TestLeanEmp2BudgetDecisions(t *testing.T) {
	defer recoverFatal(t)
	type in struct {
		Line     emp2Line
		Expenses []emp2Expense
		Requests []struct {
			Do       string
			HoldFact *emp2Hold
			Expense  *emp2Expense
			Hold     int
		}
	}
	type out struct {
		Answer    string
		Available int64
		Holds     []string
	}
	leancontract.Replay(t, "emp2/budget-decisions", func(c in) []out {
		s, l := scope(t, 1), c.Line.line(t)
		var spent []budget.Consumption
		var holds []budget.Hold
		var got []out
		for _, x := range c.Expenses {
			spent = append(spent, x.consumption(t))
		}
		capacity := func() budget.Capacity { return must(budget.ComputeCapacity(s, l, spent, holds)) }
		place := func(id int) int {
			for i, h := range holds {
				if h.Reference().ID() == uuid(200+id) {
					return i
				}
			}
			return -1
		}
		decision := func(outcome budget.Outcome, missing fmt.Stringer, err error) string {
			switch {
			case err != nil:
				return emp2Refusal(err)
			case outcome == budget.OutcomeExceeds:
				return "EXCEEDS " + missing.String()
			}
			return string(outcome)
		}
		for _, r := range c.Requests {
			answer := ""
			switch r.Do {
			case "RESERVE":
				h := *r.HoldFact
				amount := strconv.Itoa(h.Amount)
				result, err := budget.Reserve(s, capacity(), budget.HoldRequest{Reference: must(budget.NewHoldRef(s, uuid(200+h.ID))),
					Line: must(budget.NewLineRef(s, uuid(101))), Amount: &amount, ReservedAt: emp2Day(h.Day), Zones: saoPaulo,
					Category: "FUEL", Tags: emp2Tags(t, h.Org, h.Unit)})
				answer = decision(result.Outcome(), result.ShortfallCentavos(), err)
				if held, ok := result.Hold(); ok && err == nil {
					holds = append(holds, held)
				}
			case "POST":
				var hold *budget.HoldRef
				if r.Hold != 0 {
					ref := must(budget.NewHoldRef(s, uuid(200+r.Hold)))
					hold = &ref
				}
				x := r.Expense.consumption(t)
				result, err := budget.Post(s, capacity(), x, hold)
				answer = decision(result.Outcome(), result.ShortfallCentavos(), err)
				if err == nil && result.Outcome() == budget.OutcomePost {
					spent = append(spent, x)
					if used, ok := result.ConsumedHold(); ok {
						holds[place(r.Hold)] = used
					}
				}
			case "RELEASE", "EXPIRE":
				// The store finds no such hold; it has nothing to close.
				answer = "HOLD_NOT_ACTIVE"
				if i := place(r.Hold); i >= 0 {
					end := budget.Hold.Release
					if r.Do == "EXPIRE" {
						end = budget.Hold.Expire
					}
					if closed, err := end(holds[i]); err != nil {
						answer = emp2Refusal(err)
					} else {
						answer, holds[i] = "CLOSED", closed
					}
				}
			}
			row := out{Answer: answer, Available: capacity().AvailableCentavos().Int64(), Holds: []string{}}
			for _, h := range holds {
				id, _ := strconv.Atoi(h.Reference().ID()[len(h.Reference().ID())-3:])
				by := 0
				if ref, ok := h.ConsumedBy(); ok {
					by, _ = strconv.Atoi(ref.ID()[len(ref.ID())-3:])
				}
				row.Holds = append(row.Holds, fmt.Sprintf("%d %s %d", id-200, h.State(), by))
			}
			got = append(got, row)
		}
		return got
	})
}
