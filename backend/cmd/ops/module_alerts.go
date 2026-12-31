package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

// modulesUnwatched is four looks that did not happen.
const modulesUnwatched = 20 * time.Minute

// moduleRules tell the open incidents of the modules, when nobody looks at them
// any more, and when a check itself is blind (B-BR-MODULE-04, -07, -10).
func moduleRules(
	read func(context.Context) ([]modulehealth.Finding, time.Time, error),
	readBlind func(context.Context) ([]modulehealth.Finding, error),
	now func() time.Time,
) []alerts.Rule {
	incidents := func(level modulehealth.Level) func(context.Context) (bool, string, error) {
		return func(ctx context.Context) (bool, string, error) {
			open, _, err := read(ctx)
			if err != nil {
				return false, "", err
			}
			var list []string
			for _, one := range open {
				if one.Level == level {
					list = append(list, one.Module+"/"+one.Signal)
				}
			}
			return len(list) > 0, strings.Join(list, ","), nil
		}
	}
	rules := []alerts.Rule{
		{Name: "modules_broken", Severity: alerts.SeverityCritical, RenotifyOnChange: true, Check: incidents(modulehealth.Broken)},
		{Name: "modules_degraded", Severity: alerts.SeverityWarning, Cooldown: 24 * time.Hour, RenotifyOnChange: true, Check: incidents(modulehealth.Degraded)},
		{Name: "modules_unwatched", Severity: alerts.SeverityWarning, Check: func(ctx context.Context) (bool, string, error) {
			_, last, err := read(ctx)
			if err != nil {
				return false, "", err
			}
			if last.IsZero() {
				return true, "code=never_looked", nil
			}
			age := now().Sub(last)
			return age > modulesUnwatched, fmt.Sprintf("age_minutes=%d", int64(age.Minutes())), nil
		}},
		// Last so an older monitoring login without module/signal/blind grants on
		// module_signals keeps the three rules above working.
		{Name: "modules_blind", Severity: alerts.SeverityWarning, Cooldown: 24 * time.Hour, RenotifyOnChange: true, Check: func(ctx context.Context) (bool, string, error) {
			if readBlind == nil {
				return false, "", nil
			}
			blind, err := readBlind(ctx)
			if err != nil {
				return false, "", err
			}
			list := make([]string, 0, len(blind))
			for _, one := range blind {
				list = append(list, one.Module+"/"+one.Signal)
			}
			return len(list) > 0, strings.Join(list, ","), nil
		}},
	}
	return rules
}
