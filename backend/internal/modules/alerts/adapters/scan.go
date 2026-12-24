package adapters

import (
	"context"
	"errors"
	"slices"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/alerts"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	alertsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/domain"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrNotEntitled is what Paid answers for an account whose subscription lapsed:
// its rules are not evaluated, and that is not a failure.
var ErrNotEntitled = errors.New("alerts: capability required")

const (
	// scanPage bounds the rules, and so the stations, held in memory.
	scanPage = 200
	// maxConsecutiveFailures ends a run whose store does not answer.
	maxConsecutiveFailures = 10
)

type scannedRule struct {
	cursor   application.RuleCursor
	stations []string // empty when the rule cannot be evaluated now
	broken   bool
}

// EvaluateDue evaluates the enabled rules of every account in id order, from
// after the cursor, until the pass ends or the budget is spent. It examines at
// least one rule, so a pass always advances (B-BR-PR37).
func (s *Store) EvaluateDue(ctx context.Context, after application.RuleCursor, now time.Time, budget time.Duration) (application.ScanResult, error) {
	result := application.ScanResult{Next: after}
	if now.IsZero() || budget <= 0 {
		return result, errInvalid()
	}
	started := time.Now()
	var account string
	var refused error // why the rules of account are not evaluated
	failures := 0
	for {
		rules, priced, err := s.scanRules(ctx, result.Next, now)
		if err != nil {
			return result, err
		}
		for _, rule := range rules {
			if result.Read > 0 && time.Since(started) >= budget {
				return result, nil
			}
			candidates := 0
			priced := slices.ContainsFunc(rule.stations, func(id string) bool { return priced[id] })
			if !rule.broken && priced && rule.cursor.AccountID != account {
				account, refused = rule.cursor.AccountID, s.entitled(ctx, rule.cursor.AccountID)
			}
			switch {
			case rule.broken:
				result.Failed++
			case !priced:
				result.Skipped++
			default:
				err = refused
				if err == nil {
					candidates, err = s.evaluateRule(ctx, rule.cursor, now)
				}
				switch {
				case ctx.Err() != nil:
					// The rule was not evaluated: the next run takes it again.
					return result, errUnavailable()
				case err == nil:
					failures = 0
				case errors.Is(err, ErrNotEntitled):
					refused = ErrNotEntitled
					result.Lapsed++
				case errors.Is(err, errNotFoundValue):
					result.Skipped++ // disabled or deleted since the page was read
				default:
					result.Failed++
					failures++
				}
			}
			result.Read++
			result.Candidates += candidates
			result.Next = rule.cursor
			if failures >= maxConsecutiveFailures {
				return result, errUnavailable()
			}
		}
		if len(rules) < scanPage {
			result.Next, result.Done = application.RuleCursor{}, true
			return result, nil
		}
	}
}

// entitled asks, without locking the account, whether its rules are evaluated.
func (s *Store) entitled(ctx context.Context, accountID string) error {
	check := s.Entitled
	if check == nil {
		check = s.Paid
	}
	if check == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return errUnavailable()
	}
	defer rollback(tx)
	return check(ctx, tx, accountID)
}

func (s *Store) evaluateRule(ctx context.Context, rule application.RuleCursor, now time.Time) (int, error) {
	// A rule has at most ten stations, so one call covers them all.
	got, err := s.Evaluate(ctx, rule.AccountID, rule.RuleID, "", 100, now)
	return got.Candidates, err
}

// scanRules reads one page of rules and, in one more query, which of their
// stations have a current price.
func (s *Store) scanRules(ctx context.Context, after application.RuleCursor, now time.Time) ([]scannedRule, map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	const start = "00000000-0000-0000-0000-000000000000"
	if after == (application.RuleCursor{}) {
		after = application.RuleCursor{AccountID: start, RuleID: start}
	}
	query := q.New(s.Pool)
	rows, err := query.ScanRules(ctx, q.ScanRulesParams{AfterAccount: uid(after.AccountID), AfterRule: uid(after.RuleID), RowLimit: scanPage})
	if err != nil {
		return nil, nil, errUnavailable()
	}
	rules := make([]scannedRule, 0, len(rows))
	stations := []pgtype.UUID{}
	for _, row := range rows {
		rule := scannedRule{cursor: application.RuleCursor{AccountID: idString(row.AccountID), RuleID: idString(row.RuleID)}}
		parsed, _, err := parseRule(row.Payload)
		if err != nil {
			rule.broken = true
		} else if _, due := dueAt(parsed, now); due {
			rule.stations = parsed.Target.StationIDs
			for _, station := range rule.stations {
				stations = append(stations, uid(station))
			}
		}
		rules = append(rules, rule)
	}
	priced := map[string]bool{}
	if len(stations) == 0 {
		return rules, priced, nil
	}
	ids, err := query.PricedStations(ctx, q.PricedStationsParams{Stations: stations, Now: pgTimestamptz(now), Since: pgDate(now.Add(-alertsdomain.OfficialFreshness))})
	if err != nil {
		return nil, nil, errUnavailable()
	}
	for _, id := range ids {
		priced[idString(id)] = true
	}
	return rules, priced, nil
}

var _ application.ScanStore = (*Store)(nil)

// dueAt is the first instant from now at which the rule may deliver, if there
// is one within the lookahead (B-BR-PR37).
func dueAt(rule alertsdomain.Rule, now time.Time) (time.Time, bool) {
	limit := now.Add(alertsdomain.DueLookahead)
	at := nextOpen(dispatchWindow(rule), now, limit)
	return at, at.Before(limit)
}
