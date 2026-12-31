package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	qviews "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/backoffice"
	qhelpdesk "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/helpdesk"
	qorg "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	helpdeskdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/backoffice"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
	"github.com/jackc/pgx/v5/pgtype"
)

// Monitoring thresholds (INFRASTRUCTURE_PLAN budgets): oldest queued
// job past 5 minutes warns, any unacknowledged dead job pages, backup
// manifests older than 26 hours page. A rule that keeps firing reminds
// once per repeat interval (default 4 hours) when a ledger is kept.
const (
	stuckJobThreshold = 5 * time.Minute
	backupFreshHours  = 26
	defaultRepeat     = 4 * time.Hour
	evalFailedRule    = "eval_failed"
	// A request nobody answered in two weeks stops reminding; it stays in the
	// administrative queue (B-BR-EMP-647).
	pilotReminderWindow = 14 * 24 * time.Hour
	// The operator tools read no coin, so they know only the name of the job;
	// a test compares it with the coins module.
	coinVisitKind = "coins-visit"
	// A coins visit reaches its third failure about six minutes after the
	// first one, so a short fault stays quiet and a real one is told while the
	// team can still review the photo (B-BR-COIN-11).
	coinVisitFailures = 3
)

// errDBDown stops the database-backed checks once db_down fired in the
// same run: db_down already pages, and the checks after it stay unknown
// rather than green.
var errDBDown = errors.New("database unreachable")

type monitoringArgs struct {
	webhook  string
	manifest string
	state    string
	repeat   time.Duration
}

func parseMonitoringArgs(args []string) (monitoringArgs, error) {
	fs := flag.NewFlagSet("monitoring eval", flag.ContinueOnError)
	var m monitoringArgs
	fs.StringVar(&m.webhook, "webhook", "", "operator webhook URL for fired alerts (optional)")
	fs.StringVar(&m.manifest, "backup-manifest", "", "newest backup manifest for the freshness rule (optional)")
	fs.StringVar(&m.state, "state", "", "ledger file shared by scheduled runs (optional)")
	fs.DurationVar(&m.repeat, "repeat", defaultRepeat, "reminder interval for a rule that keeps firing")
	if err := fs.Parse(args); err != nil {
		return monitoringArgs{}, err
	}
	if fs.NArg() != 0 {
		return monitoringArgs{}, fmt.Errorf("unexpected arguments %q", fs.Args())
	}
	if m.repeat < 5*time.Minute {
		return monitoringArgs{}, errors.New("--repeat must be at least 5m")
	}
	return m, nil
}

func runMonitoring(args []string, getenv func(string) string) error {
	if len(args) == 0 || args[0] != "eval" {
		return fmt.Errorf("unknown monitoring command %q", strings.Join(args, " "))
	}
	parsed, err := parseMonitoringArgs(args[1:])
	if err != nil {
		return err
	}
	if v := getenv("ANPFUEL_MONITORING_WEBHOOK"); parsed.webhook == "" && v != "" {
		parsed.webhook = v
	}
	if v := getenv("ANPFUEL_BACKUP_MANIFEST"); parsed.manifest == "" && v != "" {
		parsed.manifest = v
	}
	if v := getenv("ANPFUEL_MONITORING_STATE"); parsed.state == "" && v != "" {
		parsed.state = v
	}
	return monitoringEval(parsed)
}

// monitoringEval runs every monitoring rule once against live state and
// notifies the operator route. Exit 0 when nothing is firing, exit 1 when
// anything is (cron integration treats non-zero as page). With --state the
// ledger file carries dedupe and resolution between scheduled runs.
func monitoringEval(m monitoringArgs) error {
	var ledger *alerts.Ledger
	if m.state != "" {
		loaded, err := alerts.LoadLedger(m.state)
		if err != nil {
			return err
		}
		ledger = loaded
	}
	ctx, cancel := context.WithTimeout(context.Background(), evalBudget)
	defer cancel()
	pool, cfg, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	queue := platformjobs.NewQueue(pool.Underlying())

	logRoute := alerts.LogNotifier{Log: func(msg string, args ...any) {
		fmt.Fprintln(os.Stderr, msg, args)
	}}
	dbDown := false
	dbCheck := func(check func(context.Context) (bool, string, error)) func(context.Context) (bool, string, error) {
		return func(ctx context.Context) (bool, string, error) {
			if dbDown {
				return false, "", errDBDown
			}
			return check(ctx)
		}
	}
	rules := []alerts.Rule{{
		Name: "db_down", Severity: alerts.SeverityCritical,
		Check: func(ctx context.Context) (bool, string, error) {
			if err := pool.Ping(ctx); err != nil {
				dbDown = true
				return true, "code=db_unreachable", nil
			}
			return false, "", nil
		},
	}}
	if m.manifest != "" {
		manifest := m.manifest
		rules = append(rules, alerts.Rule{
			Name: "backup_stale", Severity: alerts.SeverityCritical,
			Check: func(context.Context) (bool, string, error) {
				return backupRule(manifest, time.Now())
			},
		})
	}
	rules = append(rules, alerts.Rule{
		Name: "jobs_dead", Severity: alerts.SeverityCritical, RenotifyOnChange: true,
		Check: dbCheck(func(ctx context.Context) (bool, string, error) {
			_, dead, _, err := queue.Backlog(ctx)
			if err != nil {
				return false, "", err
			}
			return deadRule(dead)
		}),
	}, alerts.Rule{
		Name: "jobs_stuck", Severity: alerts.SeverityWarning,
		Check: dbCheck(func(ctx context.Context) (bool, string, error) {
			queued, _, oldest, err := queue.Backlog(ctx)
			if err != nil {
				return false, "", err
			}
			return stuckRule(queued, oldest, time.Now())
		}),
	}, alerts.Rule{
		Name: "pilots_waiting", Severity: alerts.SeverityWarning, Cooldown: 24 * time.Hour, RenotifyOnChange: true,
		Check: dbCheck(func(ctx context.Context) (bool, string, error) {
			since := pgtype.Timestamptz{Time: time.Now().Add(-pilotReminderWindow), Valid: true}
			waiting, err := qorg.New(pool.Underlying()).CountWaitingPilots(ctx, since)
			if err != nil {
				return false, "", err
			}
			return waiting > 0, fmt.Sprintf("waiting=%d", waiting), nil
		}),
	}, alerts.Rule{
		Name: "coin_reviews_due", Severity: alerts.SeverityWarning,
		Check: dbCheck(func(ctx context.Context) (bool, string, error) {
			soon := pgtype.Timestamptz{Time: time.Now().Add(backoffice.CoinReviewDue), Valid: true}
			due, err := qviews.New(pool.Underlying()).CountDueCoinReviews(ctx, soon)
			if err != nil {
				return false, "", err
			}
			return due > 0, fmt.Sprintf("due=%d", due), nil
		}),
	}, alerts.Rule{
		// The count grows with every visit while the fault lasts, so a change of
		// it does not notify again.
		Name: "coin_visits_waiting", Severity: alerts.SeverityWarning,
		Check: dbCheck(func(ctx context.Context) (bool, string, error) {
			waiting, err := queue.Retrying(ctx, coinVisitKind, coinVisitFailures)
			if err != nil {
				return false, "", err
			}
			return waiting > 0, fmt.Sprintf("waiting=%d", waiting), nil
		}),
	}, alerts.Rule{
		// Attachments of help reports near their budget, after which uploads are
		// refused (B-BR-HELP-05). A rule that needs a newer grant stands after the
		// older ones, so that a login without it blinds none of them.
		Name: "helpdesk_storage_high", Severity: alerts.SeverityWarning,
		Check: dbCheck(func(ctx context.Context) (bool, string, error) {
			held, err := qhelpdesk.New(pool.Underlying()).HeldBytes(ctx, qhelpdesk.HeldBytesParams{
				PictureBytes: helpdeskdomain.MaxPictureBytes, Now: pgtype.Timestamptz{Time: time.Now(), Valid: true},
			})
			if err != nil {
				return false, "", err
			}
			return helpdeskStorageRule(held, cfg.HelpdeskStorageBudgetBytes)
		}),
	})
	// These stand after them for the same reason, and need the grants of migration 000501.
	for _, rule := range sourceRules(cfg.SourceAlertsEnabled, func(ctx context.Context) ([]sourcehealth.Check, error) {
		return sourcehealth.Tell(ctx, pool.Underlying())
	}, time.Now) {
		rule.Check = dbCheck(rule.Check)
		rules = append(rules, rule)
	}
	// Needs the grant of migration 000642, so it stands after them.
	fiscal := fiscalRule(cfg.FiscalAlertsEnabled, func(ctx context.Context) ([]fiscalSignal, error) {
		return readFiscalHealth(ctx, pool.Underlying())
	})
	fiscal.Check = dbCheck(fiscal.Check)
	rules = append(rules, fiscal)
	// Its grants came without a migration, so it stands after them too. The count
	// is the one of the backoffice.
	agenda := forumAgendaRule(qviews.New(pool.Underlying()).CountForumAgendaProblems)
	agenda.Check = dbCheck(agenda.Check)
	rules = append(rules, agenda)
	// These have no switch and stand last: a login without the grants of migration
	// 000540 loses only them.
	for _, rule := range moduleRules(func(ctx context.Context) ([]modulehealth.Finding, time.Time, error) {
		return modulehealth.Open(ctx, pool.Underlying())
	}, func(ctx context.Context) ([]modulehealth.Finding, error) {
		return modulehealth.Blind(ctx, pool.Underlying())
	}, time.Now) {
		rule.Check = dbCheck(rule.Check)
		rules = append(rules, rule)
	}

	notices, firing, evalErr := runChecks(ctx, rules, alertRoute(logRoute, m.webhook, len(rules)), ledger, m.repeat, time.Now)
	for _, a := range notices {
		fmt.Fprintf(os.Stdout, "%s name=%s severity=%s detail=%s\n", strings.ToUpper(a.State), a.Name, a.Severity, a.Detail)
	}
	if ledger != nil {
		if err := saveLedger(ledger, m.state, notices, evalErr); err != nil {
			return errors.Join(evalErr, err)
		}
		if names := ledger.Firing(); len(names) > 0 {
			fmt.Fprintf(os.Stdout, "firing: %s\n", strings.Join(names, ","))
		}
	}
	if evalErr != nil {
		return evalErr
	}
	if firing {
		return errors.New("alerts firing")
	}
	fmt.Fprintln(os.Stdout, "monitoring ok: no alerts firing")
	return nil
}

// runChecks evaluates the rules, then the eval_failed meta-rule: it fires
// when a check could not run (other than behind db_down) and resolves once
// every check ran again, also when a notice could not be delivered. Raw
// check errors go to the log only; the notice carries the failing rule name
// as a code. It returns the notices sent, whether anything is firing now,
// and the evaluation error.
func runChecks(ctx context.Context, rules []alerts.Rule, notifier alerts.Notifier,
	ledger *alerts.Ledger, repeat time.Duration, clock func() time.Time) ([]alerts.Alert, bool, error) {
	for i := range rules {
		rules[i].Cooldown = max(rules[i].Cooldown, repeat)
	}
	ev := &alerts.Evaluator{Rules: rules, Notifier: notifier, Ledger: ledger, Clock: clock}
	notices, evalErr := ev.Eval(ctx)

	var checkErr *alerts.CheckError
	var undelivered *alerts.DeliveryError
	var meta *alerts.Rule
	switch {
	case evalErr == nil, !errors.As(evalErr, &checkErr) && errors.As(evalErr, &undelivered):
		meta = &alerts.Rule{Check: func(context.Context) (bool, string, error) { return false, "", nil }}
	case checkErr != nil && !errors.Is(evalErr, errDBDown):
		fmt.Fprintln(os.Stderr, "monitoring check failed:", evalErr)
		detail := "code=check_failed rule=" + checkErr.Rule
		meta = &alerts.Rule{Check: func(context.Context) (bool, string, error) { return true, detail, nil }}
	}
	if meta != nil {
		meta.Name, meta.Severity, meta.Cooldown, meta.RenotifyOnChange = evalFailedRule, alerts.SeverityCritical, repeat, true
		more, err := (&alerts.Evaluator{Rules: []alerts.Rule{*meta}, Notifier: notifier, Ledger: ledger, Clock: clock}).Eval(ctx)
		notices = append(notices, more...)
		evalErr = errors.Join(evalErr, err)
	}
	firing := false
	if ledger != nil {
		firing = len(ledger.Firing()) > 0
	} else {
		for _, a := range notices {
			firing = firing || a.State == alerts.StateFiring
		}
	}
	return notices, firing, evalErr
}

// deadRule fires when dead-lettered jobs await audited replay.
func deadRule(dead int64) (bool, string, error) {
	if dead > 0 {
		return true, fmt.Sprintf("dead=%d", dead), nil
	}
	return false, "", nil
}

// helpdeskStorageRule fires from the warning share of the budget on; budget
// zero means the default one.
func helpdeskStorageRule(held, budget int64) (bool, string, error) {
	if budget <= 0 {
		budget = helpdeskdomain.DefaultBudgetBytes
	}
	percent := int64(float64(held) / float64(budget) * 100)
	return percent >= helpdeskdomain.BudgetWarnPercent, fmt.Sprintf("used_percent=%d", percent), nil
}

// stuckRule fires when the oldest queued job exceeds the stuck budget.
// An empty queue never fires, however old the snapshot.
func stuckRule(queued int64, oldest time.Time, now time.Time) (bool, string, error) {
	if queued == 0 || oldest.IsZero() {
		return false, "", nil
	}
	if age := now.Sub(oldest); age > stuckJobThreshold {
		return true, fmt.Sprintf("oldest_queued_seconds=%d", int64(age.Seconds())), nil
	}
	return false, "", nil
}

// backupRule fires when the newest backup manifest exceeds the fresh
// window. Missing manifests fail loudly (blind freshness never counts
// as green).
func backupRule(manifest string, now time.Time) (bool, string, error) {
	info, err := os.Stat(manifest)
	if err != nil {
		return false, "", fmt.Errorf("backup manifest: %w", err)
	}
	if age := now.Sub(info.ModTime()); age > backupFreshHours*time.Hour {
		return true, fmt.Sprintf("age_hours=%d", int64(age.Hours())), nil
	}
	return false, "", nil
}

// multiNotifier fans out to the log route plus one webhook.
type multiNotifier struct {
	alerts.Notifier
	extra alerts.Notifier
}

func (m multiNotifier) Notify(ctx context.Context, alert alerts.Alert) error {
	if err := m.Notifier.Notify(ctx, alert); err != nil {
		return err
	}
	return m.extra.Notify(ctx, alert)
}
