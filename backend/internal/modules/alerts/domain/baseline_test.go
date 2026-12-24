package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

func fixed(p Price) BaselineFunc {
	return func(Predicate) *Price { return &p }
}

var evaluationInstant = time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)

func TestConditionMustBeTheSame(t *testing.T) {
	for _, tc := range []struct {
		predicate, price kernel.ConditionKind
		want             bool
	}{
		{kernel.Standard, kernel.Standard, true},
		{kernel.Cash, kernel.Cash, true},
		{kernel.Standard, kernel.Cash, false},
		{kernel.Cash, kernel.Credit, false},
		{kernel.Debit, kernel.Standard, false},
		{kernel.App, kernel.Other, false},
	} {
		rule := baseRule(t)
		rule.Predicates[0].Condition = tc.predicate
		price := Price{Source: Community, Fuel: kernel.Ethanol, Unit: kernel.Liter, Condition: tc.price, Milli: 6000, At: evaluationInstant}
		if ok, reasons := Evaluate(rule, price, nil, evaluationInstant, nil); ok != tc.want {
			t.Errorf("%s rule against %s price = %v %v", tc.predicate, tc.price, ok, reasons)
		}
	}
}

func TestBaselineMustBeComparableAndHonourBaselineHours(t *testing.T) {
	price := Price{Source: Community, Fuel: kernel.Ethanol, Unit: kernel.Liter, Condition: kernel.Standard, Milli: 6000, At: evaluationInstant}
	good := Price{Source: Community, Fuel: kernel.Ethanol, Unit: kernel.Liter, Condition: kernel.Standard, Milli: 6500, At: evaluationInstant.Add(-48 * time.Hour)}
	rule := baseRule(t)
	rule.Predicates[0] = Predicate{Kind: Change, Fuel: kernel.Ethanol, Unit: kernel.Liter, Condition: kernel.Standard, Source: Community, DropMilli: 200, BaselineHours: 48}
	if ok, reasons := Evaluate(rule, price, fixed(good), evaluationInstant, nil); !ok {
		t.Fatalf("baseline at the boundary refused %v", reasons)
	}
	for name, change := range map[string]func(*Price){
		"too recent":      func(p *Price) { p.At = evaluationInstant.Add(-47 * time.Hour) },
		"too old":         func(p *Price) { p.At = evaluationInstant.Add(-48*time.Hour - CommunityBaselineSlack - time.Minute) },
		"other condition": func(p *Price) { p.Condition = kernel.Cash },
		"other source":    func(p *Price) { p.Source = Official },
		"other fuel":      func(p *Price) { p.Fuel = kernel.GasolineRegular },
	} {
		baseline := good
		change(&baseline)
		if ok, reasons := Evaluate(rule, price, fixed(baseline), evaluationInstant, nil); ok || !containsReason(reasons, "missing-baseline") {
			t.Errorf("%s baseline = %v %v", name, ok, reasons)
		}
	}
}

func TestEachChangePredicateAsksItsOwnBaseline(t *testing.T) {
	price := Price{Source: Community, Fuel: kernel.Ethanol, Unit: kernel.Liter, Condition: kernel.Standard, Milli: 6000, At: evaluationInstant}
	change := Predicate{Kind: Change, Fuel: kernel.Ethanol, Unit: kernel.Liter, Condition: kernel.Standard, Source: Community, DropMilli: 200}
	rule := baseRule(t)
	short, long := change, change
	short.BaselineHours, long.BaselineHours = 24, 120
	rule.Predicates, rule.Operator = []Predicate{short, long}, "AND"
	asked := []int64{}
	baselines := func(p Predicate) *Price {
		asked = append(asked, p.BaselineHours)
		b := price
		b.At, b.Milli = price.At.Add(-time.Duration(p.BaselineHours)*time.Hour), 6300
		return &b
	}
	if ok, reasons := Evaluate(rule, price, baselines, evaluationInstant, nil); !ok || len(asked) != 2 || asked[0] != 24 || asked[1] != 120 {
		t.Fatalf("baselines %v %v %v", ok, asked, reasons)
	}
}
