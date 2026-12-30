package alerts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ledgerRun evaluates rules once at the given minute offset, the way a
// cron-driven process does: a fresh Evaluator sharing only the ledger.
func ledgerRun(t *testing.T, l *Ledger, n Notifier, minute int, rules ...Rule) ([]Alert, error) {
	t.Helper()
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC).Add(time.Duration(minute) * time.Minute)
	ev := &Evaluator{Rules: rules, Notifier: n, Ledger: l, Clock: func() time.Time { return at }}
	return ev.Eval(context.Background())
}

func fixedRule(name string, firing *bool, detail *string) Rule {
	return Rule{Name: name, Severity: SeverityCritical, Cooldown: 4 * time.Hour,
		Check: func(context.Context) (bool, string, error) { return *firing, *detail, nil }}
}

func TestLedgerDedupesAcrossProcessesAndResolvesOnce(t *testing.T) {
	l := &Ledger{}
	n := &captureNotifier{}
	firing, detail := true, "code=db_unreachable"
	rule := fixedRule("db_down", &firing, &detail)

	for minute := 0; minute < 60; minute += 5 {
		if _, err := ledgerRun(t, l, n, minute, rule); err != nil {
			t.Fatal(err)
		}
	}
	if len(n.alerts) != 1 || n.alerts[0].State != StateFiring {
		t.Fatalf("an hour of firing sent %+v, want one firing notice", n.alerts)
	}
	if got := l.Firing(); len(got) != 1 || got[0] != "db_down" {
		t.Errorf("ledger firing = %v", got)
	}
	// The repeat interval reminds once it has passed.
	if _, err := ledgerRun(t, l, n, 240, rule); err != nil || len(n.alerts) != 2 {
		t.Fatalf("reminder after 4h: %d notices, %v", len(n.alerts), err)
	}
	firing = false
	for _, minute := range []int{245, 250} {
		if _, err := ledgerRun(t, l, n, minute, rule); err != nil {
			t.Fatal(err)
		}
	}
	if len(n.alerts) != 3 || n.alerts[2].State != StateResolved || n.alerts[2].Name != "db_down" ||
		n.alerts[2].Severity != SeverityCritical || n.alerts[2].Detail != "" {
		t.Fatalf("resolution = %+v, want exactly one resolved notice", n.alerts)
	}
	if len(l.Firing()) != 0 {
		t.Errorf("resolved rule still in ledger: %v", l.Firing())
	}
}

func TestLedgerRenotifiesChangedDetailOnlyWhenTheRuleAsks(t *testing.T) {
	l := &Ledger{}
	n := &captureNotifier{}
	firing, dead, age := true, "dead=1", "oldest_queued_seconds=400"
	deadRule := fixedRule("jobs_dead", &firing, &dead)
	deadRule.RenotifyOnChange = true
	stuckRule := fixedRule("jobs_stuck", &firing, &age)

	if _, err := ledgerRun(t, l, n, 0, deadRule, stuckRule); err != nil || len(n.alerts) != 2 {
		t.Fatalf("first run: %d notices, %v", len(n.alerts), err)
	}
	dead, age = "dead=2", "oldest_queued_seconds=700"
	if _, err := ledgerRun(t, l, n, 5, deadRule, stuckRule); err != nil {
		t.Fatal(err)
	}
	if len(n.alerts) != 3 || n.alerts[2].Name != "jobs_dead" || n.alerts[2].Detail != "dead=2" {
		t.Errorf("notices = %+v, want only the new dead count re-sent", n.alerts)
	}
}

func TestLedgerKeepsUnsentNoticesForTheNextRun(t *testing.T) {
	l := &Ledger{}
	firing, detail := true, "dead=3"
	rule := fixedRule("jobs_dead", &firing, &detail)
	if _, err := ledgerRun(t, l, &captureNotifier{fail: true}, 0, rule); err == nil {
		t.Fatal("failed route reported as delivered")
	}
	if len(l.Firing()) != 0 {
		t.Fatalf("undelivered notice recorded as sent: %v", l.Firing())
	}
	n := &captureNotifier{}
	if _, err := ledgerRun(t, l, n, 5, rule); err != nil || len(n.alerts) != 1 {
		t.Errorf("retry run sent %d notices, %v; want the pending one", len(n.alerts), err)
	}
	// A resolution that cannot be delivered is retried too.
	firing = false
	if _, err := ledgerRun(t, l, &captureNotifier{fail: true}, 10, rule); err == nil {
		t.Fatal("failed resolution reported as delivered")
	}
	if len(l.Firing()) != 1 {
		t.Errorf("undelivered resolution dropped the ledger entry")
	}
}

// refusingNotifier is a route that takes every notice but those of one rule.
type refusingNotifier struct {
	captureNotifier
	refused string
}

func (r *refusingNotifier) Notify(ctx context.Context, alert Alert) error {
	if alert.Name == r.refused {
		return errors.New("route refused it")
	}
	return r.captureNotifier.Notify(ctx, alert)
}

func TestARefusedNoticeDoesNotSilenceTheRulesAfterIt(t *testing.T) {
	firing, detail := true, "dead=3"
	first, second := fixedRule("db_down", &firing, &detail), fixedRule("jobs_dead", &firing, &detail)
	blind := Rule{Name: "jobs_stuck", Severity: SeverityWarning,
		Check: func(context.Context) (bool, string, error) { return false, "", errors.New("permission denied") }}

	for _, ledger := range []*Ledger{{}, nil} {
		n := &refusingNotifier{refused: "db_down"}
		fired, err := ledgerRun(t, ledger, n, 0, first, second)
		var refused *DeliveryError
		if !errors.As(err, &refused) || refused.Rule != "db_down" {
			t.Fatalf("err = %v, want the refused rule by name", err)
		}
		if len(n.alerts) != 1 || n.alerts[0].Name != "jobs_dead" || len(fired) != 1 {
			t.Fatalf("delivered %+v, returned %+v, want the second rule", n.alerts, fired)
		}
		if ledger == nil {
			continue
		}
		if got := ledger.Firing(); len(got) != 1 || got[0] != "jobs_dead" {
			t.Errorf("ledger = %v, want only what was delivered", got)
		}
	}

	// A check that cannot run still ends the evaluation, and hides no failed send.
	n := &refusingNotifier{refused: "db_down"}
	_, err := ledgerRun(t, &Ledger{}, n, 0, first, blind, second)
	var refused *DeliveryError
	var check *CheckError
	if !errors.As(err, &refused) || !errors.As(err, &check) || check.Rule != "jobs_stuck" || len(n.alerts) != 0 {
		t.Errorf("err = %v, delivered %+v; want both faults and nothing after the blind rule", err, n.alerts)
	}
}

func TestCheckErrorNamesTheBlindRuleAndKeepsLaterEntries(t *testing.T) {
	l := &Ledger{Rules: map[string]LedgerEntry{"jobs_stuck": {Severity: SeverityWarning, Detail: "x"}}}
	n := &captureNotifier{}
	blind := Rule{Name: "jobs_dead", Severity: SeverityCritical,
		Check: func(context.Context) (bool, string, error) { return false, "", errors.New("permission denied") }}
	quiet := Rule{Name: "jobs_stuck", Severity: SeverityWarning,
		Check: func(context.Context) (bool, string, error) { return false, "", nil }}
	_, err := ledgerRun(t, l, n, 0, blind, quiet)
	var checkErr *CheckError
	if !errors.As(err, &checkErr) || checkErr.Rule != "jobs_dead" {
		t.Fatalf("err = %v, want CheckError for jobs_dead", err)
	}
	if len(n.alerts) != 0 || len(l.Firing()) != 1 {
		t.Errorf("a blind evaluation resolved later rules: notices %+v, ledger %v", n.alerts, l.Firing())
	}
}

func TestLedgerFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alerts-state.json")
	l, err := LoadLedger(path)
	if err != nil || len(l.Firing()) != 0 {
		t.Fatalf("missing file = %+v, %v; want empty ledger", l, err)
	}
	firing, detail := true, "dead=5"
	if _, err := ledgerRun(t, l, &captureNotifier{}, 0, fixedRule("jobs_dead", &firing, &detail)); err != nil {
		t.Fatal(err)
	}
	if err := l.Save(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("state file mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
	again, err := LoadLedger(path)
	if err != nil || again.Rules["jobs_dead"].Detail != "dead=5" {
		t.Errorf("reloaded = %+v, %v", again, err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLedger(path); err == nil {
		t.Error("corrupt state accepted as empty")
	}
}

func TestWebhookNotifierTitlesAndPriorities(t *testing.T) {
	type seen struct{ title, priority string }
	var got []seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, seen{r.Header.Get("X-Title"), r.Header.Get("X-Priority")})
	}))
	defer srv.Close()
	n := WebhookNotifier{URL: srv.URL}
	for _, a := range []Alert{
		{Name: "jobs_dead", Severity: SeverityCritical, State: StateFiring},
		{Name: "jobs_stuck", Severity: SeverityWarning, State: StateFiring},
		{Name: "jobs_dead", Severity: SeverityCritical, State: StateResolved},
	} {
		if err := n.Notify(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	want := []seen{{"critical: jobs_dead", "high"}, {"warning: jobs_stuck", "default"}, {"resolved: jobs_dead", "low"}}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Errorf("notice %d headers = %+v, want %+v", i, got, want[i])
		}
	}
}
