package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

// The rule tells the number of the backoffice and nothing else (B-BR-FOR-20):
// once when it changes, once a day while it stays, and once when it is over.
func TestTheForumAgendaRuleTellsTheNumberOnly(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 5, 0, 0, time.UTC)
	ledger := &alerts.Ledger{}
	var problems int64
	run := func() (told []string) {
		t.Helper()
		log := &noticeLog{}
		rules := []alerts.Rule{forumAgendaRule(func(context.Context) (int64, error) { return problems, nil })}
		if _, _, err := runChecks(t.Context(), rules, log, ledger, defaultRepeat, func() time.Time { return at }); err != nil {
			t.Fatal(err)
		}
		for _, notice := range log.got {
			if notice.Severity != alerts.SeverityWarning {
				t.Errorf("severity = %s", notice.Severity)
			}
			told = append(told, notice.Name+" "+notice.State+" "+notice.Detail)
		}
		return told
	}
	for _, step := range []struct {
		name     string
		wait     time.Duration
		problems int64
		want     []string
	}{
		{"an agenda in order", 0, 0, nil},
		{"two posts need a person", 5 * time.Minute, 2, []string{"forum_agenda_problems firing problems=2"}},
		{"the next run", 5 * time.Minute, 2, nil},
		{"past the usual reminder", 23 * time.Hour, 2, nil},
		{"a day later", time.Hour, 2, []string{"forum_agenda_problems firing problems=2"}},
		{"one more post", 5 * time.Minute, 3, []string{"forum_agenda_problems firing problems=3"}},
		{"solved", 5 * time.Minute, 0, []string{"forum_agenda_problems resolved "}},
		{"the run after that", 5 * time.Minute, 0, nil},
	} {
		at, problems = at.Add(step.wait), step.problems
		if got := run(); !slices.Equal(got, step.want) {
			t.Errorf("%s told %q, want %q", step.name, got, step.want)
		}
	}
}

// A database that was not given the grant yet is unknown, never quiet.
func TestTheForumAgendaRuleIsLoudWhenItCannotRead(t *testing.T) {
	log := &noticeLog{}
	rules := []alerts.Rule{
		scriptedRule("jobs_dead", func() (bool, string, error) { return true, "dead=1", nil }),
		forumAgendaRule(func(context.Context) (int64, error) {
			return 0, errors.New("permission denied for table forum_post_schedules")
		}),
	}
	_, firing, err := runChecks(t.Context(), rules, log, &alerts.Ledger{}, defaultRepeat, time.Now)
	if err == nil || !firing || len(log.got) != 2 || log.got[0].Name != "jobs_dead" || log.got[1].Name != evalFailedRule ||
		log.got[1].Detail != "code=check_failed rule=forum_agenda_problems" {
		t.Fatalf("firing %v, err %v, notices %+v", firing, err, log.got)
	}
}
