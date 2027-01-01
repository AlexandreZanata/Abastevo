package main

import (
	"context"
	"fmt"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

// A post edited weeks before its date counts until somebody schedules it again,
// so a reminder every few hours would only teach not to read it.
const forumAgendaReminder = 24 * time.Hour

// forumAgendaRule tells that scheduled forum posts need a person (B-BR-FOR-20).
// Their dates are not jobs, so no other rule sees them. The notice carries the
// number only.
func forumAgendaRule(count func(context.Context) (int64, error)) alerts.Rule {
	return alerts.Rule{
		Name: "forum_agenda_problems", Severity: alerts.SeverityWarning, Cooldown: forumAgendaReminder, RenotifyOnChange: true,
		Check: func(ctx context.Context) (bool, string, error) {
			problems, err := count(ctx)
			if err != nil {
				return false, "", err
			}
			return problems > 0, fmt.Sprintf("problems=%d", problems), nil
		},
	}
}
