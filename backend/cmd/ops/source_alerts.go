package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

const (
	// The check runs once a day, so six hours are left for a late one.
	sourceChecksStale = 30 * time.Hour
	// A person needs weeks to renew a table by hand, and a daily reminder would only
	// teach not to read it.
	sourcesReminder = 30 * 24 * time.Hour
	// Prices stop while a week is held.
	heldReminder = 24 * time.Hour
)

// sourceRules tell what the daily check of the sources found (B-BR-HEALTH-09). Turned
// off, they stay in the list, read nothing and close what was open.
func sourceRules(enabled bool, read func(context.Context) ([]sourcehealth.Check, error), now func() time.Time) []alerts.Rule {
	rule := func(name string, cooldown time.Duration, renotify bool, judge func([]sourcehealth.Check) (bool, string)) alerts.Rule {
		return alerts.Rule{
			Name: name, Severity: alerts.SeverityWarning, Cooldown: cooldown, RenotifyOnChange: renotify,
			Check: func(ctx context.Context) (bool, string, error) {
				if !enabled {
					return false, "", nil
				}
				checks, err := read(ctx)
				if err != nil {
					return false, "", err
				}
				firing, detail := judge(checks)
				return firing, detail, nil
			},
		}
	}
	return []alerts.Rule{
		rule("sources_unhealthy", sourcesReminder, true, unhealthySources),
		rule("survey_held", heldReminder, true, heldSurvey),
		rule("source_health_stale", 0, false, func(checks []sourcehealth.Check) (bool, string) {
			return staleChecks(checks, now())
		}),
	}
}

// unhealthySources lists what a person can change. A source that somebody switched off
// is not a problem, and a held survey has a rule of its own.
func unhealthySources(checks []sourcehealth.Check) (bool, string) {
	var list []string
	for _, check := range checks {
		switch {
		case check.State == sourcehealth.Healthy, check.State == sourcehealth.Off, check.Reason == sourcehealth.ReasonImportOff:
		case check.Source == sourcehealth.Survey && check.State == sourcehealth.Held:
		default:
			list = append(list, check.Source+"="+string(check.State))
		}
	}
	slices.Sort(list)
	return len(list) > 0, strings.Join(list, ",")
}

func heldSurvey(checks []sourcehealth.Check) (bool, string) {
	for _, check := range checks {
		if check.Source == sourcehealth.Survey && check.State == sourcehealth.Held {
			return true, check.Detail
		}
	}
	return false, ""
}

func staleChecks(checks []sourcehealth.Check, now time.Time) (bool, string) {
	if len(checks) == 0 {
		return true, "code=never_checked"
	}
	newest := slices.MaxFunc(checks, func(a, b sourcehealth.Check) int { return a.CheckedAt.Compare(b.CheckedAt) })
	age := now.Sub(newest.CheckedAt)
	return age > sourceChecksStale, fmt.Sprintf("age_hours=%d", int64(age.Hours()))
}
