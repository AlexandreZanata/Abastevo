package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/alerts"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	alertsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) Dispatch(ctx context.Context, now time.Time, limit int) (application.DispatchResult, error) {
	if now.IsZero() || limit < 1 || limit > 25 {
		return application.DispatchResult{}, errInvalid()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	rows, err := q.New(s.Pool).DueInbox(ctx, q.DueInboxParams{Now: pgTimestamptz(now), RowLimit: int32(limit)})
	if err != nil {
		return application.DispatchResult{}, errUnavailable()
	}
	result := application.DispatchResult{}
	for _, row := range rows {
		switch outcome, err := s.dispatchOne(ctx, row, now); {
		case err != nil:
			return result, err
		case outcome == "dispatched":
			result.Dispatched++
		case outcome == "dropped" || outcome == "unknown":
			result.Dropped++
		case outcome != "":
			result.Skipped++
		}
	}
	return result, nil
}

type dispatchCandidate struct {
	RuleID       string `json:"rule_id"`
	RuleRevision int64  `json:"rule_revision"`
	Source       string `json:"source"`
	StationID    string `json:"station_id"`
	PriceID      string `json:"price_id"`
	Fuel         string `json:"fuel"`
	Unit         string `json:"unit"`
	Condition    string `json:"condition"`
	Qualifier    string `json:"qualifier"`
	Milli        int64  `json:"milli"`
	At           string `json:"at"`
	Ended        bool   `json:"ended"`
}

// lapsedRetry is how long a candidate of a lapsed subscription waits.
const lapsedRetry = time.Hour

// dispatchOne settles one due candidate in its own transaction: it is
// dispatched, dropped, or given a later due time so that it holds nothing back
// (B-BR-PR33). The locks are taken as everywhere else: account, rule, item. An
// empty outcome means another run settled it first.
func (s *Store) dispatchOne(ctx context.Context, due q.DueInboxRow, now time.Time) (string, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", errUnavailable()
	}
	defer rollback(tx)
	outcome, err := s.settle(ctx, tx, q.New(tx), due, now)
	if err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", errUnavailable()
	}
	return outcome, nil
}

func (s *Store) settle(ctx context.Context, tx pgx.Tx, query *q.Queries, due q.DueInboxRow, now time.Time) (string, error) {
	accountID := idString(due.AccountID)
	var candidate dispatchCandidate
	readable := json.Unmarshal(due.Payload, &candidate) == nil && candidate.RuleID != ""
	expired := !now.Before(due.CreatedAt.Time.Add(alertsdomain.CandidateTTL))
	var lapsed error
	var rule q.GetRuleRow
	found := false
	if readable && !expired && s.Paid != nil {
		lapsed = s.Paid(ctx, tx, accountID)
	}
	// Nothing of a deleted account is written, also if the deletion was
	// committed after the candidate was listed (B-BR-PR12a). After the
	// entitlement check, which holds the account row for update.
	if err := lockActiveAlertOwner(ctx, tx, accountID); errors.Is(err, errNotFound()) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if readable && !expired {
		var err error
		rule, err = query.GetRule(ctx, q.GetRuleParams{AccountID: due.AccountID, RuleID: uid(candidate.RuleID)})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", errUnavailable()
		}
		found = err == nil
	}
	locked, err := query.LockDueInbox(ctx, q.LockDueInboxParams{AccountID: due.AccountID, InboxID: due.InboxID, Now: pgTimestamptz(now)})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errUnavailable()
	}
	row := q.DueInboxRow(locked)
	// Evaluation may have ended it since it was listed; this read is locked.
	var current dispatchCandidate
	ended := json.Unmarshal(row.Payload, &current) == nil && current.Ended
	mark := func(status string) (string, error) {
		return s.markInbox(ctx, query, row, status, now)
	}
	// A candidate revived since it was listed is looked at again later.
	expires := row.CreatedAt.Time.Add(alertsdomain.CandidateTTL)
	switch {
	case !now.Before(expires):
		return mark("dropped")
	case !readable:
		return mark("unknown")
	case ended:
		return mark("dropped")
	case expired:
		return "", nil
	// Switching a rule off and on moves its revision but not its content.
	case !found || rule.Deleted || !rule.Enabled || candidate.RuleRevision < rule.ContentRevision:
		return mark("dropped")
	}
	// A waiting candidate comes back no later than its expiry.
	wait := func(until time.Time) (string, error) {
		if until.After(expires) {
			until = expires
		}
		n, err := query.DeferInbox(ctx, q.DeferInboxParams{AccountID: row.AccountID, InboxID: row.InboxID, DueAt: pgTimestamptz(until)})
		if err != nil || n == 0 {
			return "", errUnavailable()
		}
		return "skipped", nil
	}
	if lapsed != nil {
		return wait(now.Add(lapsedRetry))
	}
	parsed, _, err := parseRule(rule.Payload)
	if err != nil {
		return mark("unknown")
	}
	cooled, err := s.cooledUntil(ctx, query, accountID, candidate.RuleID, parsed)
	if err != nil {
		return "", err
	}
	open := dispatchWindow(parsed)
	if now.Before(cooled) || !open(now) {
		from := now.Add(time.Minute).Truncate(time.Minute)
		if cooled.After(now) {
			from = cooled
			// The cooldown outlives the candidate: it goes now, so that a later
			// pass can create it again in time for its window.
			// Judged without the slack: it decides when to send, not which
			// candidate is left waiting.
			if !nextOpen(open, cooled.Add(cooldownSlack), expires).Before(expires) {
				return mark("dropped")
			}
		}
		return wait(nextOpen(open, from, expires))
	}
	if matches, err := s.recheck(ctx, query, parsed, candidate, now); err != nil {
		return "", err
	} else if !matches {
		return mark("dropped")
	}
	return mark("dispatched")
}

func (s *Store) markInbox(ctx context.Context, query *q.Queries, row q.DueInboxRow, status string, now time.Time) (string, error) {
	var documented map[string]any
	if json.Unmarshal(row.Payload, &documented) != nil {
		documented = map[string]any{}
	}
	documented["dispatch_status"] = status
	recorded, _ := json.Marshal(documented)
	var dispatchedAt pgtype.Timestamptz
	if status == "dispatched" {
		dispatchedAt = pgTimestamptz(now)
	}
	n, err := query.MarkInbox(ctx, q.MarkInboxParams{AccountID: row.AccountID, InboxID: row.InboxID, Status: status, Payload: recorded, DispatchedAt: dispatchedAt})
	if err != nil || n == 0 {
		return "", errUnavailable()
	}
	return status, nil
}

// dispatchWindow tells whether an instant is inside the delivery days and
// window of the rule and outside its quiet hours. An unreadable schedule is
// never open.
func dispatchWindow(rule alertsdomain.Rule) func(time.Time) bool {
	schedule := rule.Schedule
	loc, err := alertsdomain.Location(schedule.Timezone)
	if err != nil {
		return func(time.Time) bool { return false }
	}
	return func(at time.Time) bool {
		local := at.In(loc)
		if !slices.Contains(schedule.Days, int(local.Weekday())) {
			return false
		}
		minute := local.Hour()*60 + local.Minute()
		inside, err := alertsdomain.WindowContains(minute, schedule.WindowStart, schedule.WindowEnd)
		if err != nil || !inside {
			return false
		}
		if schedule.QuietStart == schedule.QuietEnd {
			return true
		}
		quiet, err := alertsdomain.WindowContains(minute, schedule.QuietStart, schedule.QuietEnd)
		return err == nil && !quiet
	}
}

// nextOpen is the first whole minute from "from" at which the window is open, or
// "until" if there is none before it. At most one day is walked.
func nextOpen(open func(time.Time) bool, from, until time.Time) time.Time {
	for at := from; at.Before(until); at = at.Truncate(time.Minute).Add(time.Minute) {
		if open(at) {
			return at
		}
	}
	return until
}

// cooldownSlack is one dispatch interval: the job never runs at exactly the same
// instant, so a cooldown of a day measured exactly would end just after the run
// of the next day and push the delivery later until a window is missed.
const cooldownSlack = time.Minute

// cooledUntil is when the rule may dispatch again; zero if it may now.
func (s *Store) cooledUntil(ctx context.Context, query *q.Queries, accountID, ruleID string, rule alertsdomain.Rule) (time.Time, error) {
	if rule.Schedule.CooldownHours <= 0 {
		return time.Time{}, nil
	}
	last, err := query.LastDispatch(ctx, q.LastDispatchParams{AccountID: uid(accountID), RuleID: uid(ruleID)})
	if err != nil {
		return time.Time{}, errUnavailable()
	}
	if !last.Valid {
		return time.Time{}, nil
	}
	return last.Time.Add(time.Duration(rule.Schedule.CooldownHours)*time.Hour - cooldownSlack), nil
}

// recheck evaluates the rule again on the candidate's station: the same price
// must still be the public one and the rule, baseline included, must still
// match it (B-BR-PR22).
func (s *Store) recheck(ctx context.Context, query *q.Queries, rule alertsdomain.Rule, candidate dispatchCandidate, now time.Time) (bool, error) {
	for _, key := range priceKeys(rule) {
		if string(key.source) != candidate.Source || string(key.fuel) != candidate.Fuel || string(key.unit) != candidate.Unit || string(key.condition) != candidate.Condition {
			continue
		}
		prices, err := s.snapshotPrices(ctx, query, key, []pgtype.UUID{uid(candidate.StationID)}, now)
		if err != nil {
			return false, err
		}
		for _, price := range prices {
			// A republished row is the same price; another survey date is not.
			if price.Qualifier != candidate.Qualifier || price.Price.Milli != candidate.Milli ||
				(key.source == alertsdomain.Official && price.Price.At.Format(time.RFC3339) != candidate.At) {
				continue
			}
			if matched, _ := alertsdomain.Evaluate(rule, price.Price, price.baseline, now, nil); matched {
				return true, nil
			}
		}
	}
	return false, nil
}

var _ application.DispatchStore = (*Store)(nil)
