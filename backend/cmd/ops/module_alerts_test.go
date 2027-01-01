package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

func TestModuleRulesTellEachChangeOnce(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return at }
	var open []modulehealth.Finding
	read := func(context.Context) ([]modulehealth.Finding, time.Time, error) { return open, at, nil }
	ledger, route := &alerts.Ledger{}, &noticeLog{}
	eval := func() []alerts.Alert {
		t.Helper()
		route.got = nil
		at = at.Add(5 * time.Minute)
		if _, _, err := runChecks(context.Background(), moduleRules(read, nil, clock), route, ledger, defaultRepeat, clock); err != nil {
			t.Fatal(err)
		}
		return route.got
	}
	told := func(got []alerts.Alert, want ...alerts.Alert) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("notices = %+v, want %+v", got, want)
		}
		for i := range want {
			got[i].FiredAt = ""
			if got[i] != want[i] {
				t.Fatalf("notice = %+v, want %+v", got[i], want[i])
			}
		}
	}

	told(eval())
	forum := modulehealth.Finding{Module: "forum", Signal: "http", Level: modulehealth.Broken, Detail: "answered=9 failed=9 slow=0 refused=0"}
	prices := modulehealth.Finding{Module: "prices", Signal: "jobs", Level: modulehealth.Degraded, Detail: "anp-import:dead=1,failing=0,late=0"}
	open = []modulehealth.Finding{forum, prices}
	told(eval(),
		alerts.Alert{Name: "modules_broken", Severity: alerts.SeverityCritical, State: alerts.StateFiring, Detail: "forum/http"},
		alerts.Alert{Name: "modules_degraded", Severity: alerts.SeverityWarning, State: alerts.StateFiring, Detail: "prices/jobs"})
	told(eval())

	// What got worse moves to the critical notice at once, with all of its kind.
	prices.Level = modulehealth.Broken
	open = []modulehealth.Finding{forum, prices}
	told(eval(),
		alerts.Alert{Name: "modules_broken", Severity: alerts.SeverityCritical, State: alerts.StateFiring, Detail: "forum/http,prices/jobs"},
		alerts.Alert{Name: "modules_degraded", Severity: alerts.SeverityWarning, State: alerts.StateResolved})
	open = nil
	told(eval(), alerts.Alert{Name: "modules_broken", Severity: alerts.SeverityCritical, State: alerts.StateResolved})
}

func TestModulesUnwatchedFiresAfterTwentyMinutes(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		last   time.Time
		fires  bool
		detail string
	}{
		{now, false, "age_minutes=0"},
		{now.Add(-20 * time.Minute), false, "age_minutes=20"},
		{now.Add(-20*time.Minute - time.Second), true, "age_minutes=20"},
		{now.Add(-3 * time.Hour), true, "age_minutes=180"},
		{time.Time{}, true, "code=never_looked"},
	} {
		rules := moduleRules(func(context.Context) ([]modulehealth.Finding, time.Time, error) { return nil, c.last, nil },
			nil, func() time.Time { return now })
		unwatched := rules[2]
		fires, detail, err := unwatched.Check(context.Background())
		if unwatched.Name != "modules_unwatched" || err != nil || fires != c.fires || detail != c.detail {
			t.Errorf("last look %v: %s fires=%v detail=%q err=%v", c.last, unwatched.Name, fires, detail, err)
		}
	}
}

// Without the tables or their grants nothing is known, so no rule is green.
func TestModuleRulesAreBlindWithoutTheirTables(t *testing.T) {
	refused := errors.New("permission denied for table module_incidents")
	rules := moduleRules(func(context.Context) ([]modulehealth.Finding, time.Time, error) { return nil, time.Time{}, refused },
		func(context.Context) ([]modulehealth.Finding, error) { return nil, refused }, time.Now)
	for _, rule := range rules {
		if fires, _, err := rule.Check(context.Background()); fires || !errors.Is(err, refused) {
			t.Errorf("%s: fires=%v err=%v, want the error", rule.Name, fires, err)
		}
	}
}

// B-BR-MODULE-10: a blind check fires modules_blind, renotifies on list change,
// and resolves once every check answers again.
func TestModulesBlindFiresAndResolves(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return at }
	var blind []modulehealth.Finding
	read := func(context.Context) ([]modulehealth.Finding, time.Time, error) { return nil, at, nil }
	readBlind := func(context.Context) ([]modulehealth.Finding, error) { return blind, nil }
	ledger, route := &alerts.Ledger{}, &noticeLog{}
	eval := func() []alerts.Alert {
		t.Helper()
		route.got = nil
		at = at.Add(5 * time.Minute)
		if _, _, err := runChecks(context.Background(), moduleRules(read, readBlind, clock), route, ledger, defaultRepeat, clock); err != nil {
			t.Fatal(err)
		}
		return route.got
	}
	if got := eval(); len(got) != 0 {
		t.Fatalf("clean = %+v, want quiet", got)
	}
	blind = []modulehealth.Finding{{Module: "coins", Signal: "balance-differs", Level: modulehealth.Unknown}}
	got := eval()
	if len(got) != 1 || got[0].Name != "modules_blind" || got[0].Severity != alerts.SeverityWarning || got[0].State != alerts.StateFiring || got[0].Detail != "coins/balance-differs" {
		t.Fatalf("one blind = %+v", got)
	}
	if got := eval(); len(got) != 0 {
		t.Fatalf("same blind = %+v, want quiet", got)
	}
	blind = append(blind, modulehealth.Finding{Module: "forum", Signal: "agenda-late", Level: modulehealth.Unknown})
	got = eval()
	if len(got) != 1 || got[0].Name != "modules_blind" || got[0].Detail != "coins/balance-differs,forum/agenda-late" {
		t.Fatalf("two blind = %+v", got)
	}
	blind = nil
	got = eval()
	if len(got) != 1 || got[0].Name != "modules_blind" || got[0].State != alerts.StateResolved {
		t.Fatalf("resolved = %+v", got)
	}
}
