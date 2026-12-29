package main

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestFiscalRuleNamesOnlyOpenCases(t *testing.T) {
	healthy := make([]fiscalSignal, len(fiscalSignals))
	for i, signal := range fiscalSignals {
		healthy[i].Signal = signal.name
	}
	with := func(change func([]fiscalSignal)) []fiscalSignal {
		out := slices.Clone(healthy)
		change(out)
		return out
	}
	for name, tc := range map[string]struct {
		found  []fiscalSignal
		fail   error
		firing bool
		detail string
		broken bool
	}{
		"healthy":           {found: healthy},
		"abandoned is info": {found: with(func(s []fiscalSignal) { s[10].Cases = 4 })},
		"open":              {found: with(func(s []fiscalSignal) { s[0].Cases, s[7].Cases = 1, 3 }), firing: true, detail: "nfe_review=1,billing_unsettled=3"},
		"lost signal":       {found: healthy[1:], broken: true},
		"no answer":         {broken: true},
		"other signal":      {found: with(func(s []fiscalSignal) { s[2].Signal = "new" }), broken: true},
		"refused":           {fail: errors.New("permission"), broken: true},
	} {
		rule := fiscalRule(true, func(context.Context) ([]fiscalSignal, error) { return tc.found, tc.fail })
		firing, detail, err := rule.Check(t.Context())
		if firing != tc.firing || detail != tc.detail || (err != nil) != tc.broken {
			t.Errorf("%s: %v %q %v", name, firing, detail, err)
		}
	}
	off := fiscalRule(false, func(context.Context) ([]fiscalSignal, error) { t.Fatal("read while off"); return nil, nil })
	if firing, _, err := off.Check(t.Context()); firing || err != nil {
		t.Fatal(firing, err)
	}
}
