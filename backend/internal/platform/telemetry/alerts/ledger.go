package alerts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Ledger is the notification memory that one-shot evaluations share, for
// example a cron job every five minutes. It holds the last notice sent for
// each firing rule. A rule notifies when it starts firing, again after its
// cooldown (the repeat interval), immediately when its detail changes if
// the rule asks for that, and once more with a resolved notice when it
// stops firing.
type Ledger struct {
	Rules map[string]LedgerEntry `json:"rules"`
}

// LedgerEntry is the last notice sent for a firing rule.
type LedgerEntry struct {
	Severity   string    `json:"severity"`
	Detail     string    `json:"detail"`
	Since      time.Time `json:"since"`
	NotifiedAt time.Time `json:"notified_at"`
}

// LoadLedger reads the ledger file. A missing file is an empty ledger; an
// unreadable or corrupt one fails loudly, because guessing would either
// flood the route or swallow a page.
func LoadLedger(path string) (*Ledger, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Ledger{Rules: map[string]LedgerEntry{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("alerts: read ledger: %w", err)
	}
	var l Ledger
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, fmt.Errorf("alerts: corrupt ledger %s: %w", path, err)
	}
	if l.Rules == nil {
		l.Rules = map[string]LedgerEntry{}
	}
	return &l, nil
}

// Save writes the ledger atomically (temporary file, then rename) with
// mode 0600 in the target directory.
func (l *Ledger) Save(path string) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".alerts-ledger-*")
	if err != nil {
		return fmt.Errorf("alerts: write ledger: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("alerts: write ledger: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("alerts: write ledger: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("alerts: write ledger: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("alerts: write ledger: %w", err)
	}
	return nil
}

// Firing returns the names of the rules the ledger holds as firing, sorted.
func (l *Ledger) Firing() []string {
	names := make([]string, 0, len(l.Rules))
	for name := range l.Rules {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// decide returns the notice a rule evaluation calls for, if any.
func (l *Ledger) decide(rule Rule, firing bool, detail string, cooldown time.Duration, now time.Time) (Alert, bool) {
	entry, known := l.Rules[rule.Name]
	at := now.UTC().Format(time.RFC3339)
	if !firing {
		if !known {
			return Alert{}, false
		}
		return Alert{Name: rule.Name, Severity: entry.Severity, State: StateResolved, FiredAt: at}, true
	}
	if known && now.Sub(entry.NotifiedAt) < cooldown &&
		(entry.Detail == detail || !rule.RenotifyOnChange) {
		return Alert{}, false
	}
	return Alert{Name: rule.Name, Severity: rule.Severity, State: StateFiring, Detail: detail, FiredAt: at}, true
}

// record stores a delivered notice.
func (l *Ledger) record(alert Alert, now time.Time) {
	if l.Rules == nil {
		l.Rules = map[string]LedgerEntry{}
	}
	if alert.State == StateResolved {
		delete(l.Rules, alert.Name)
		return
	}
	since := now
	if prev, ok := l.Rules[alert.Name]; ok {
		since = prev.Since
	}
	l.Rules[alert.Name] = LedgerEntry{Severity: alert.Severity, Detail: alert.Detail, Since: since, NotifiedAt: now}
}

// noticeHeaders returns the X-Title and X-Priority webhook headers. Push
// relays such as ntfy display them; other receivers ignore them.
func noticeHeaders(alert Alert) (title, priority string) {
	switch {
	case alert.State == StateResolved:
		return "resolved: " + alert.Name, "low"
	case alert.Severity == SeverityCritical:
		return "critical: " + alert.Name, "high"
	default:
		return alert.Severity + ": " + alert.Name, "default"
	}
}
