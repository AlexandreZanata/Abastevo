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

// moduleRules tell the open incidents of the modules, and that nobody looks at
// them any more (B-BR-MODULE-04, -07).
func moduleRules(read func(context.Context) ([]modulehealth.Finding, time.Time, error), now func() time.Time) []alerts.Rule {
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
	return []alerts.Rule{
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
	}
}
