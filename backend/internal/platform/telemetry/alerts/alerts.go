package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Severities. Critical pages; warning notifies the daily channel.
const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
)

// DefaultCooldown suppresses refires of a continuously firing rule.
const DefaultCooldown = 15 * time.Minute

var (
	ErrBadRule     = errors.New("alerts: invalid rule")
	ErrBadNotifier = errors.New("alerts: invalid notifier")
)

// Notification states. A resolved notice is sent once when a rule that the
// ledger holds as firing stops firing.
const (
	StateFiring   = "firing"
	StateResolved = "resolved"
)

// Rule is one evaluated condition. Check returns firing plus a stable,
// identifier-free detail (error codes and counts, never payload).
// RenotifyOnChange makes a ledger-backed evaluation notify again as soon as
// the detail changes (for example a higher dead-job count) instead of
// waiting for the cooldown; leave it off for details that drift every run,
// such as ages.
type Rule struct {
	Name             string
	Severity         string
	Cooldown         time.Duration
	RenotifyOnChange bool
	Check            func(ctx context.Context) (firing bool, detail string, err error)
}

// CheckError names the rule whose check failed. Evaluation stops there:
// rules after it are neither notified nor resolved, because a blind rule
// never counts as green.
type CheckError struct {
	Rule string
	Err  error
}

func (e *CheckError) Error() string { return fmt.Sprintf("alerts: check %q: %v", e.Rule, e.Err) }

func (e *CheckError) Unwrap() error { return e.Err }

// DeliveryError names the rule whose notice the route did not take. The rules
// after it are still evaluated.
type DeliveryError struct {
	Rule string
	Err  error
}

func (e *DeliveryError) Error() string { return fmt.Sprintf("alerts: notify %q: %v", e.Rule, e.Err) }

func (e *DeliveryError) Unwrap() error { return e.Err }

// Alert is the fired notification payload: fixed fields only, so no
// caller context can leak identifiers into the route.
type Alert struct {
	Name     string `json:"name"`
	Severity string `json:"severity"`
	State    string `json:"state"`
	Detail   string `json:"detail"`
	FiredAt  string `json:"fired_at"`
}

// Notifier delivers alerts to exactly one operator route.
type Notifier interface {
	Notify(ctx context.Context, alert Alert) error
}

// Evaluator runs rules with per-rule cooldown dedupe. Without a Ledger the
// cooldown lives in this process; with one, one-shot runs (cron) share it
// and resolved notices are sent.
type Evaluator struct {
	Rules    []Rule
	Notifier Notifier
	Clock    func() time.Time
	Ledger   *Ledger
	mu       sync.Mutex
	lastFire map[string]time.Time
}

func (e *Evaluator) now() time.Time {
	if e.Clock != nil {
		return e.Clock()
	}
	return time.Now()
}

// Eval runs every rule: firing rules notify unless still cooling down;
// check errors fail the evaluation loudly with a *CheckError (a blind rule
// never counts as green). A notice that the route does not take is a
// *DeliveryError and the rules after it still run; the returned error joins
// all of them. Returned alerts are the notices sent, also when a rule fails.
// A notice is recorded only after delivery, so a failed route retries on the
// next run.
func (e *Evaluator) Eval(ctx context.Context) ([]Alert, error) {
	if len(e.Rules) == 0 {
		return nil, fmt.Errorf("%w: no rules", ErrBadRule)
	}
	if e.Notifier == nil {
		return nil, fmt.Errorf("%w: no notifier", ErrBadNotifier)
	}
	now := e.now()
	var fired []Alert
	var undelivered error
	for _, rule := range e.Rules {
		if rule.Name == "" || rule.Check == nil {
			return nil, fmt.Errorf("%w: %q", ErrBadRule, rule.Name)
		}
		if rule.Severity != SeverityCritical && rule.Severity != SeverityWarning {
			return nil, fmt.Errorf("%w: severity of %q", ErrBadRule, rule.Name)
		}
		firing, detail, err := rule.Check(ctx)
		if err != nil {
			return fired, errors.Join(undelivered, &CheckError{Rule: rule.Name, Err: err})
		}
		cooldown := rule.Cooldown
		if cooldown <= 0 {
			cooldown = DefaultCooldown
		}
		if e.Ledger != nil {
			alert, send := e.Ledger.decide(rule, firing, detail, cooldown, now)
			if !send {
				continue
			}
			if err := e.Notifier.Notify(ctx, alert); err != nil {
				undelivered = errors.Join(undelivered, &DeliveryError{Rule: rule.Name, Err: err})
				continue
			}
			e.Ledger.record(alert, now)
			fired = append(fired, alert)
			continue
		}
		if !firing {
			continue
		}
		e.mu.Lock()
		if e.lastFire == nil {
			e.lastFire = map[string]time.Time{}
		}
		last, ok := e.lastFire[rule.Name]
		if ok && now.Sub(last) < cooldown {
			e.mu.Unlock()
			continue
		}
		e.lastFire[rule.Name] = now
		e.mu.Unlock()
		alert := Alert{
			Name: rule.Name, Severity: rule.Severity, State: StateFiring,
			Detail: detail, FiredAt: now.UTC().Format(time.RFC3339),
		}
		if err := e.Notifier.Notify(ctx, alert); err != nil {
			undelivered = errors.Join(undelivered, &DeliveryError{Rule: rule.Name, Err: err})
			continue
		}
		fired = append(fired, alert)
	}
	return fired, undelivered
}

// LogNotifier writes alerts to the service log: the persistence-free
// route that always works, audited with the regular log retention.
type LogNotifier struct {
	Log func(msg string, args ...any)
}

// Notify implements Notifier.
func (l LogNotifier) Notify(_ context.Context, alert Alert) error {
	if l.Log == nil {
		return fmt.Errorf("%w: no log sink", ErrBadNotifier)
	}
	msg := "alert firing"
	if alert.State == StateResolved {
		msg = "alert resolved"
	}
	l.Log(msg, "name", alert.Name, "severity", alert.Severity,
		"detail", alert.Detail, "fired_at", alert.FiredAt)
	return nil
}

// WebhookNotifier POSTs alerts as JSON to one operator endpoint with a
// bounded timeout. Non-2xx responses fail loudly for retry.
type WebhookNotifier struct {
	URL     string
	Client  *http.Client
	Timeout time.Duration
}

// Notify implements Notifier.
func (w WebhookNotifier) Notify(ctx context.Context, alert Alert) error {
	if w.URL == "" {
		return fmt.Errorf("%w: empty webhook URL", ErrBadNotifier)
	}
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	raw, err := json.Marshal(alert)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(raw))
	if err != nil {
		return withoutAddress(err)
	}
	req.Header.Set("Content-Type", "application/json")
	title, priority := noticeHeaders(alert)
	req.Header.Set("X-Title", title)
	req.Header.Set("X-Priority", priority)
	resp, err := client.Do(req)
	if err != nil {
		return withoutAddress(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("alerts: webhook status %d", resp.StatusCode)
	}
	return nil
}

// withoutAddress keeps the cause of a failed request. net/http puts the whole
// address before it, and the address of a private topic is its only secret.
func withoutAddress(err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		return failed.Err
	}
	return err
}
