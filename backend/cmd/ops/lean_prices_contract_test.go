package main

import (
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

func TestLeanPricesSourceAlert(t *testing.T) {
	type in struct {
		Checks []struct {
			Survey    bool   `json:"survey"`
			State     string `json:"state"`
			ImportOff bool   `json:"import_off"`
		} `json:"checks"`
	}
	type out struct {
		List int  `json:"list"`
		Held bool `json:"held"`
	}
	leancontract.Replay(t, "prices/source-alert", func(c in) out {
		var checks []sourcehealth.Check
		for _, one := range c.Checks {
			check := sourcehealth.Check{Source: sourcehealth.Tolls, State: sourcehealth.State(one.State), Reason: "synthetic"}
			if one.Survey {
				check.Source = sourcehealth.Survey
			}
			if one.ImportOff {
				check.Reason = sourcehealth.ReasonImportOff
			}
			checks = append(checks, check)
		}
		var answer out
		firing, list := unhealthySources(checks)
		if list != "" {
			answer.List = len(strings.Split(list, ","))
		}
		if firing != (answer.List > 0) {
			t.Errorf("firing %t with the list %q", firing, list)
		}
		answer.Held, _ = heldSurvey(checks)
		return answer
	})
}

func TestLeanPricesSourceStale(t *testing.T) {
	type in struct {
		Ages []int `json:"ages"`
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "prices/source-stale", func(c in) bool {
		var checks []sourcehealth.Check
		for _, age := range c.Ages {
			checks = append(checks, sourcehealth.Check{CheckedAt: now.Add(-time.Duration(age) * time.Second)})
		}
		stale, _ := staleChecks(checks, now)
		return stale
	})
}
