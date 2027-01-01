package payable_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain/payable"
	fueling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Payable.lean. A reference is
// its organization and its number; organization 1 asks.

type leanCost struct {
	ID, Org, Source, Day int
	Company              int64
	Kind                 string
	State                expense.ReviewState
}

func (c leanCost) entry(t *testing.T) expense.Entry {
	t.Helper()
	source := uuid(c.Source)
	if c.Kind == "DIRECT" {
		source = "?"
	}
	company := strconv.FormatInt(c.Company, 10)
	at := fmt.Sprintf("2026-11-%02dT15:00:00Z", c.Day)
	x, err := sourceExpense(uuid(c.Org), uuid(c.ID), c.Kind, source, company, company, at)
	if err != nil {
		t.Fatalf("%+v: %v", c, err)
	}
	return expense.Entry{Expense: x, State: c.State}
}

type leanInput struct {
	Ref                                        []int
	Kind                                       payable.Kind
	Beneficiary, Supplier, Document, Statement []int
	Lines                                      []struct {
		Cost   leanCost
		PaidBy []int
		Amount *string
	}
	Many int
}

func (c leanInput) input(t *testing.T) payable.Input {
	t.Helper()
	ref, err := payable.NewPayableRef(vectorScope(uuid(c.Ref[0])), uuid(c.Ref[1]))
	if err != nil {
		t.Fatal(err)
	}
	in := payable.Input{Reference: ref, Kind: c.Kind}
	if c.Beneficiary != nil {
		in.Beneficiary = employeeRef(uuid(c.Beneficiary[0]), uuid(c.Beneficiary[1]))
	}
	if c.Supplier != nil {
		in.Supplier = supplierRef(uuid(c.Supplier[0]), uuid(c.Supplier[1]))
	}
	if c.Document != nil {
		in.Document = documentRef(uuid(c.Document[0]), uuid(c.Document[1]))
	}
	if c.Statement != nil {
		statement, err := payable.NewStatementRef(vectorScope(uuid(c.Statement[0])), uuid(c.Statement[1]))
		if err != nil {
			t.Fatal(err)
		}
		in.Statement = &statement
	}
	for _, l := range c.Lines {
		x := l.Cost.entry(t)
		line := payable.Line{Source: payable.Source{Expense: x.Expense, State: x.State, Payer: fueling.Company},
			Amount: l.Amount}
		if l.PaidBy != nil {
			line.Source.Payer, line.Source.PaidBy = fueling.Employee, employeeRef(uuid(l.PaidBy[0]), uuid(l.PaidBy[1]))
		}
		in.Lines = append(in.Lines, line)
	}
	for i := range c.Many {
		x := leanCost{ID: 1000 + i, Org: 1, Source: 5000 + i, Day: 7, Company: 1, Kind: "FUELING",
			State: expense.Approved}.entry(t)
		in.Lines = append(in.Lines, companyLine(x, "1"))
	}
	return in
}

type leanAct struct {
	Settle int
	Amount int64
	Reason [][2]any
}

// do settles or cancels; the answer is the payable after it, also when it is refused.
func (a leanAct) do(t *testing.T, p payable.Payable) (payable.Payable, string) {
	t.Helper()
	var next payable.Payable
	var err error
	if a.Reason == nil {
		next, err = settle(p, vectorScope("A"), "A", uuid(a.Settle), strconv.FormatInt(a.Amount, 10))
	} else {
		marks := map[string]string{"LETTER": "a", "WIDE": "漢", "SPACE": " ", "CONTROL": "\n", "BROKEN": "\xff"}
		var reason strings.Builder
		for _, run := range a.Reason {
			mark, known := marks[run[0].(string)]
			if !known {
				t.Fatalf("unknown mark %v", run)
			}
			reason.WriteString(strings.Repeat(mark, int(run[1].(float64))))
		}
		next, err = p.Cancel(vectorScope("A"), reason.String())
		if err == nil && next.CancelReason() != reason.String() {
			t.Error("the reason was changed")
		}
	}
	if err != nil {
		return p, errorCode(err)
	}
	return next, "OK"
}

func TestLeanEmp1Payable(t *testing.T) {
	type out struct {
		Error      string
		Obligation int64
	}
	leancontract.Replay(t, "emp1/payable", func(c leanInput) out {
		p, err := payable.New(vectorScope("A"), c.input(t))
		if err != nil {
			return out{Error: errorCode(err)}
		}
		if p.State() != payable.Open || p.RemainingCentavos() != p.ObligationCentavos() {
			t.Errorf("%+v: a new obligation is %s with %d left", c, p.State(), p.RemainingCentavos())
		}
		return out{Obligation: p.ObligationCentavos()}
	})
}

func TestLeanEmp1PayableLife(t *testing.T) {
	type in struct {
		Input leanInput
		Acts  []leanAct
	}
	leancontract.Replay(t, "emp1/payable-life", func(c in) []string {
		p, err := payable.New(vectorScope("A"), c.Input.input(t))
		if err != nil {
			t.Fatal(err)
		}
		answers := []string{}
		for _, a := range c.Acts {
			var code string
			p, code = a.do(t, p)
			if err := p.CheckState(p.State()); err != nil {
				t.Errorf("%+v: the derived state is refused: %v", c, err)
			}
			answers = append(answers, fmt.Sprintf("%s %s %d %d", code, p.State(), p.SettledCentavos(), p.RemainingCentavos()))
		}
		return answers
	})
}

func TestLeanEmp1PayableViews(t *testing.T) {
	type in struct {
		Costs    []leanCost
		Payables []struct {
			Input leanInput
			Acts  []leanAct
		}
	}
	type value struct {
		Cost, Obligation, Settled, Remaining int64
		Counts                               []int
	}
	type out struct {
		Error string
		Value *value
	}
	period, err := expense.NewReportingPeriod("2026-11-05", "2026-11-20")
	if err != nil {
		t.Fatal(err)
	}
	leancontract.Replay(t, "emp1/payable-views", func(c in) out {
		var costs []expense.Entry
		for _, x := range c.Costs {
			costs = append(costs, x.entry(t))
		}
		var payables []payable.Payable
		for _, x := range c.Payables {
			p, err := payable.New(vectorScope("A"), x.Input.input(t))
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range x.Acts {
				p, _ = a.do(t, p)
			}
			payables = append(payables, p)
		}
		v, err := payable.ComputeViews(vectorScope("A"), period, expense.BasisApproved, costs, payables)
		if err != nil {
			return out{Error: errorCode(err)}
		}
		return out{Value: &value{Cost: v.Cost().FigureCentavos().Int64(), Obligation: v.ObligationCentavos().Int64(),
			Settled: v.SettledCentavos().Int64(), Remaining: v.RemainingCentavos().Int64(),
			Counts: []int{v.OpenCount(), v.PartiallySettledCount(), v.SettledCount(), v.CancelledCount()}}}
	})
}
