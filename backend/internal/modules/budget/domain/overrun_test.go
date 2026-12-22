package domain_test

import (
	"strings"
	"testing"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
)

func TestOverrunRule(t *testing.T) {
	for name, v := range map[string]struct {
		rule  budget.OverrunRule
		valid bool
	}{
		"off":                       {budget.OverrunRule{}, true},
		"allowed without a maximum": {budget.OverrunRule{Allowed: true}, true},
		"one centavo":               {budget.OverrunRule{Allowed: true, Maximum: 1}, true},
		"largest":                   {budget.OverrunRule{Allowed: true, Maximum: 1_000_000_000_000}, true},
		"above the largest":         {budget.OverrunRule{Allowed: true, Maximum: 1_000_000_000_001}, false},
		"negative":                  {budget.OverrunRule{Allowed: true, Maximum: -1}, false},
		"a maximum while off":       {budget.OverrunRule{Maximum: 1}, false},
	} {
		if err := v.rule.Validate(); (err == nil) != v.valid {
			t.Error(name, err)
		}
	}
	lines := func(over ...int64) (l []budget.LineOverrun) {
		for _, v := range over {
			l = append(l, budget.LineOverrun{Over: v})
		}
		return l
	}
	for name, v := range map[string]struct {
		rule  budget.OverrunRule
		lines []budget.LineOverrun
		want  bool
	}{
		"off":               {budget.OverrunRule{}, lines(1), false},
		"no maximum":        {budget.OverrunRule{Allowed: true}, lines(1, 9_000_000_000_000), true},
		"at the maximum":    {budget.OverrunRule{Allowed: true, Maximum: 100}, lines(99, 100), true},
		"one line above it": {budget.OverrunRule{Allowed: true, Maximum: 100}, lines(1, 101), false},
	} {
		if v.rule.Covers(v.lines) != v.want {
			t.Error(name)
		}
	}
}

func TestBudgetException(t *testing.T) {
	const line, other = "10000000-0000-4000-8000-000000000001", "10000000-0000-4000-8000-000000000002"
	valid := func(change func(*budget.Exception)) error {
		e := budget.Exception{PolicyRevision: 1, Reason: "Pneu furado na estrada", Lines: []budget.LineOverrun{{LineID: line, Over: 1}, {LineID: other, Over: 2}}}
		change(&e)
		return e.Validate()
	}
	if err := valid(func(*budget.Exception) {}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*budget.Exception){
		"no rule":        func(e *budget.Exception) { e.PolicyRevision = 0 },
		"no reason":      func(e *budget.Exception) { e.Reason = "" },
		"blank reason":   func(e *budget.Exception) { e.Reason = " \u00a0" },
		"long reason":    func(e *budget.Exception) { e.Reason = strings.Repeat("é", 281) },
		"two lines":      func(e *budget.Exception) { e.Reason = "a\nb" },
		"no line":        func(e *budget.Exception) { e.Lines = nil },
		"repeated line":  func(e *budget.Exception) { e.Lines[1].LineID = line },
		"no amount":      func(e *budget.Exception) { e.Lines[0].Over = 0 },
		"unknown syntax": func(e *budget.Exception) { e.Lines[0].LineID = strings.ToUpper(line) + "x" },
		"too many lines": func(e *budget.Exception) { e.Lines = make([]budget.LineOverrun, budget.ExceptionLines+1) },
	} {
		if valid(change) == nil {
			t.Error(name)
		}
	}
}
