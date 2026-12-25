package main

import (
	"context"
	"errors"
	"testing"
	"time"

	coinsjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

type noticeLog struct{ got []alerts.Alert }

func (n *noticeLog) Notify(_ context.Context, a alerts.Alert) error {
	n.got = append(n.got, a)
	return nil
}

func scriptedRule(name string, outcome func() (bool, string, error)) alerts.Rule {
	return alerts.Rule{Name: name, Severity: alerts.SeverityCritical,
		Check: func(context.Context) (bool, string, error) { return outcome() }}
}

func TestParseMonitoringArgs(t *testing.T) {
	m, err := parseMonitoringArgs([]string{"--state", "/state/alerts.json", "--repeat", "6h"})
	if err != nil || m.state != "/state/alerts.json" || m.repeat != 6*time.Hour {
		t.Fatalf("args = %+v, %v", m, err)
	}
	if m, _ := parseMonitoringArgs(nil); m.repeat != defaultRepeat {
		t.Errorf("default repeat = %v", m.repeat)
	}
	for _, args := range [][]string{{"--repeat", "1m"}, {"stray"}} {
		if _, err := parseMonitoringArgs(args); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

func TestRunChecksPagesBlindChecksOnceAndResolves(t *testing.T) {
	ledger := &alerts.Ledger{}
	n := &noticeLog{}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return at }
	var deadErr error
	rules := func() []alerts.Rule {
		return []alerts.Rule{
			scriptedRule("db_down", func() (bool, string, error) { return false, "", nil }),
			scriptedRule("jobs_dead", func() (bool, string, error) { return false, "", deadErr }),
		}
	}

	deadErr = errors.New("permission denied for table job_dead_acknowledgements")
	for range 3 {
		if _, firing, err := runChecks(context.Background(), rules(), n, ledger, time.Hour, clock); err == nil || !firing {
			t.Fatalf("blind check = firing %v, err %v; want both", firing, err)
		}
		at = at.Add(5 * time.Minute)
	}
	if len(n.got) != 1 || n.got[0].Name != evalFailedRule || n.got[0].Detail != "code=check_failed rule=jobs_dead" {
		t.Fatalf("notices = %+v, want one eval_failed naming the rule", n.got)
	}

	deadErr = nil
	notices, firing, err := runChecks(context.Background(), rules(), n, ledger, time.Hour, clock)
	if err != nil || firing || len(notices) != 1 || notices[0].State != alerts.StateResolved || notices[0].Name != evalFailedRule {
		t.Fatalf("recovery = %+v, firing %v, %v; want one eval_failed resolution", notices, firing, err)
	}
}

func TestRunChecksLetsDBDownSpeakForTheDatabase(t *testing.T) {
	ledger := &alerts.Ledger{}
	n := &noticeLog{}
	rules := []alerts.Rule{
		scriptedRule("db_down", func() (bool, string, error) { return true, "code=db_unreachable", nil }),
		scriptedRule("jobs_dead", func() (bool, string, error) { return false, "", errDBDown }),
	}
	_, firing, err := runChecks(context.Background(), rules, n, ledger, time.Hour, time.Now)
	if err == nil || !firing {
		t.Fatalf("db down = firing %v, err %v", firing, err)
	}
	if len(n.got) != 1 || n.got[0].Name != "db_down" {
		t.Errorf("notices = %+v, want db_down only", n.got)
	}
	if got := ledger.Firing(); len(got) != 1 || got[0] != "db_down" {
		t.Errorf("ledger = %v, want db_down only", got)
	}
}

func TestRunChecksQuietWithoutLedger(t *testing.T) {
	n := &noticeLog{}
	quiet := []alerts.Rule{scriptedRule("jobs_dead", func() (bool, string, error) { return false, "", nil })}
	if notices, firing, err := runChecks(context.Background(), quiet, n, nil, time.Hour, time.Now); err != nil || firing || len(notices) != 0 {
		t.Errorf("quiet run = %+v, %v, %v", notices, firing, err)
	}
	loud := []alerts.Rule{scriptedRule("jobs_dead", func() (bool, string, error) { return true, "dead=2", nil })}
	if _, firing, err := runChecks(context.Background(), loud, n, nil, time.Hour, time.Now); err != nil || !firing {
		t.Errorf("firing run = %v, %v", firing, err)
	}
}

// A renamed job would leave coin_visits_waiting quiet forever.
func TestTheCoinVisitRuleWatchesTheJobOfTheCoinsModule(t *testing.T) {
	if coinVisitKind != coinsjobs.VisitKind {
		t.Errorf("the rule watches %q, the coins module queues %q", coinVisitKind, coinsjobs.VisitKind)
	}
}
