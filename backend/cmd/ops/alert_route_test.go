package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

// brokenRoute refuses the notices of the named rules, or all of them.
type brokenRoute struct {
	noticeLog
	refuses []string
}

func (b *brokenRoute) Notify(ctx context.Context, a alerts.Alert) error {
	if b.refuses == nil || slices.Contains(b.refuses, a.Name) {
		return errors.New("route down")
	}
	return b.noticeLog.Notify(ctx, a)
}

// The host check reads the age of the ledger, so a run that could tell nobody
// must not renew it.
func TestARunThatToldNobodyLeavesTheLedgerOld(t *testing.T) {
	fires := scriptedRule("jobs_dead", func() (bool, string, error) { return true, "dead=1", nil })
	stuck := scriptedRule("jobs_stuck", func() (bool, string, error) { return true, "oldest_queued_seconds=400", nil })
	quiet := scriptedRule("jobs_stuck", func() (bool, string, error) { return false, "", nil })
	blind := scriptedRule("jobs_stuck", func() (bool, string, error) { return false, "", errors.New("permission denied") })
	dbDown := scriptedRule("db_down", func() (bool, string, error) { return true, "code=db_unreachable", nil })
	behind := scriptedRule("jobs_stuck", func() (bool, string, error) { return false, "", errDBDown })
	for name, c := range map[string]struct {
		rules   []alerts.Rule
		refuses []string
		renewed bool
		undone  string
	}{
		"every notice refused":        {rules: []alerts.Rule{fires, stuck}, undone: "jobs_dead"},
		"eval_failed refused":         {rules: []alerts.Rule{blind}, undone: evalFailedRule},
		"refused, then a blind check": {rules: []alerts.Rule{fires, blind}, undone: evalFailedRule},
		"refused with the database":   {rules: []alerts.Rule{dbDown, behind}, undone: "db_down"},
		"one of two delivered":        {rules: []alerts.Rule{fires, stuck}, refuses: []string{"jobs_dead"}, renewed: true, undone: "jobs_dead"},
		"nothing to tell":             {rules: []alerts.Rule{quiet}, renewed: true},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ledger.json")
			ledger := &alerts.Ledger{}
			if err := ledger.Save(path); err != nil {
				t.Fatal(err)
			}
			old := time.Now().Add(-time.Hour).Truncate(time.Second)
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
			delivered, _, evalErr := runChecks(context.Background(), c.rules, &brokenRoute{refuses: c.refuses}, ledger, time.Hour, time.Now)
			if c.undone != "" && (evalErr == nil || !strings.Contains(evalErr.Error(), `notify "`+c.undone+`"`)) {
				t.Errorf("err = %v, want the undelivered %s", evalErr, c.undone)
			}
			if err := saveLedger(ledger, path, delivered, evalErr); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil || info.ModTime().Equal(old) == c.renewed {
				t.Errorf("ledger of %v, %v; renewed should be %v", info.ModTime(), err, c.renewed)
			}
		})
	}
}

// A refused notice says nothing about the checks: they all ran.
func TestARefusedNoticeStillEndsEvalFailed(t *testing.T) {
	ledger := &alerts.Ledger{Rules: map[string]alerts.LedgerEntry{evalFailedRule: {Severity: alerts.SeverityCritical}}}
	route := &brokenRoute{refuses: []string{"jobs_dead"}}
	fires := scriptedRule("jobs_dead", func() (bool, string, error) { return true, "dead=1", nil })
	if _, _, err := runChecks(context.Background(), []alerts.Rule{fires}, route, ledger, time.Hour, time.Now); err == nil {
		t.Fatal("a refused notice passed as delivered")
	}
	if len(route.got) != 1 || route.got[0].Name != evalFailedRule || route.got[0].State != alerts.StateResolved {
		t.Errorf("delivered %+v, want eval_failed resolved", route.got)
	}
}

func TestASilentRouteFitsTheRun(t *testing.T) {
	for rules := range 60 {
		if all := time.Duration(rules+1) * sendLimit(rules); all > sendBudget {
			t.Errorf("%d rules may send for %v", rules, all)
		}
	}
	if sendLimit(1) != 10*time.Second || sendBudget > evalBudget*3/4 {
		t.Errorf("one rule waits %v, all sends %v of %v", sendLimit(1), sendBudget, evalBudget)
	}

	// The route itself obeys the limit: so many rules leave each send 10 ms.
	release := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer silent.Close()
	defer close(release)
	const crowd = 7999
	log := &noticeLog{}
	started := time.Now()
	err := alertRoute(log, silent.URL, crowd).Notify(context.Background(), alerts.Alert{Name: "jobs_dead"})
	if took := time.Since(started); !errors.Is(err, context.DeadlineExceeded) || took > 5*time.Second {
		t.Errorf("a silent route = %v after %v, want its limit of %v", err, took, sendLimit(crowd))
	}
	if err := alertRoute(log, "", crowd).Notify(context.Background(), alerts.Alert{Name: "jobs_dead"}); err != nil || len(log.got) != 2 {
		t.Errorf("without a webhook = %v, %d notices in the log, want both", err, len(log.got))
	}
}
