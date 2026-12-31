package domain_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Budget.lean. A day is a day
// of November 2026; organization 1 asks.

type emp1Target struct {
	Org  int
	Kind budget.DimensionKind
	ID   int
}

type emp1Line struct {
	Org, ID, Start, Stop, DimensionOrg int
	Kind                               budget.DimensionKind
	Target                             *emp1Target
	Filter, Limit                      *string
}

func emp1Day(n int) string { return fmt.Sprintf("2026-11-%02d", n) }

func (c emp1Line) line(t *testing.T) (budget.Line, error) {
	t.Helper()
	var goal *budget.Target
	if c.Target != nil {
		x := target(t, scope(t, c.Target.Org), c.Target.Kind, 700+c.Target.ID)
		goal = &x
	}
	dimension, err := budget.NewDimension(scope(t, c.DimensionOrg), c.Kind, goal, c.Filter)
	if err != nil {
		return budget.Line{}, err
	}
	return budget.NewLine(scope(t, 1), budget.LineInput{Reference: must(budget.NewLineRef(scope(t, c.Org), uuid(c.ID))),
		Start: emp1Day(c.Start), End: emp1Day(c.Stop), Dimension: dimension, Limit: c.Limit})
}

func emp1Refusal(err error) string {
	for code, known := range map[string]error{"INVALID": budget.ErrInvalid, "SCOPE": budget.ErrScope,
		"OUT_OF_PERIOD": budget.ErrOutOfPeriod, "DIMENSION_MISMATCH": budget.ErrDimension} {
		if errors.Is(err, known) {
			return code
		}
	}
	return fmt.Sprint(err)
}

func TestLeanEmp1BudgetLine(t *testing.T) {
	defer recoverFatal(t)
	type out struct {
		Answer string
		Limit  int64
	}
	leancontract.Replay(t, "emp1/budget-line", func(c emp1Line) out {
		l, err := c.line(t)
		if err != nil {
			return out{Answer: emp1Refusal(err)}
		}
		if goal, named := l.Dimension().Target(); named != (c.Target != nil) || named && goal.Kind() != c.Kind {
			t.Errorf("%+v: the target of the line is another one", c)
		}
		return out{Answer: "OK", Limit: l.LimitCentavos()}
	})
}

func TestLeanEmp1BudgetFact(t *testing.T) {
	defer recoverFatal(t)
	type in struct {
		Line emp1Line
		Fact struct {
			Org, Day int
			Tags     []emp1Target
			Category string
			Hold     *int
		}
	}
	leancontract.Replay(t, "emp1/budget-fact", func(c in) string {
		l := must(c.Line.line(t))
		f, s := c.Fact, scope(t, c.Fact.Org)
		tagScope, targets := s, []budget.Target{}
		for _, x := range f.Tags {
			tagScope = scope(t, x.Org)
			targets = append(targets, target(t, tagScope, x.Kind, 700+x.ID))
		}
		tags, err := budget.NewTags(tagScope, targets...)
		if err != nil {
			return emp1Refusal(err)
		}
		at, amount := time.Date(2026, 11, f.Day, 12, 0, 0, 0, time.UTC), "10"
		if f.Hold != nil {
			var hold budget.Hold
			hold, err = budget.NewHold(s, budget.HoldInput{Reference: must(budget.NewHoldRef(s, uuid(200))),
				Line: must(budget.NewLineRef(s, uuid(*f.Hold))), Amount: &amount, ReservedAt: at, Zones: saoPaulo,
				Category: f.Category, Tags: tags, State: budget.HoldActive})
			if err == nil {
				_, err = budget.ComputeCapacity(scope(t, 1), l, nil, []budget.Hold{hold})
			}
		} else {
			cost := must(expense.NewExpense(s, expense.ExpenseInput{Reference: must(expense.NewExpenseRef(s, uuid(9))),
				Origin:   must(expense.NewOrigin(s, expense.KindDirect, nil)),
				Category: must(expense.ParseCategory(f.Category)), Amounts: must(expense.NewAmounts(&amount, &amount)),
				Competence: &orgtime.Declaration{OccurredAt: at, EntryZone: "UTC"}, Zones: saoPaulo}))
			err = l.Covers(budget.Consumption{Entry: expense.Entry{Expense: cost, State: expense.Approved}, Tags: tags})
		}
		if err != nil {
			return emp1Refusal(err)
		}
		return "OK"
	})
}
