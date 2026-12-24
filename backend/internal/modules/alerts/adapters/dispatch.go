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
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return application.DispatchResult{}, errUnavailable()
	}
	defer rollback(tx)
	query := q.New(tx)
	rows, err := query.DueInbox(ctx, q.DueInboxParams{Now: pgTimestamptz(now), RowLimit: int32(limit)})
	if err != nil {
		return application.DispatchResult{}, errUnavailable()
	}
	result := application.DispatchResult{}
	for _, row := range rows {
		switch outcome, err := s.dispatchOne(ctx, tx, query, row, now); {
		case err != nil:
			return result, err
		case outcome == "dispatched":
			result.Dispatched++
		case outcome == "dropped" || outcome == "unknown":
			result.Dropped++
		default:
			result.Skipped++
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return application.DispatchResult{}, errUnavailable()
	}
	return result, nil
}

type dispatchCandidate struct {
	RuleID       string `json:"rule_id"`
	RuleRevision int64  `json:"rule_revision"`
	Source       string `json:"source"`
	StationID    string `json:"station_id"`
	PriceID      string `json:"price_id"`
	Milli        int64  `json:"milli"`
	At           string `json:"at"`
}

// lapsedRetry is how long a candidate of a lapsed subscription waits.
const lapsedRetry = time.Hour

// dispatchOne settles one due candidate: it is dispatched, dropped for good, or
// given a later due time so that it holds nothing back (B-BR-PR33).
func (s *Store) dispatchOne(ctx context.Context, tx pgx.Tx, query *q.Queries, row q.DueInboxRow, now time.Time) (string, error) {
	accountID := idString(row.AccountID)
	mark := func(status string) (string, error) {
		return s.markInbox(ctx, query, row, status, now)
	}
	expires := row.CreatedAt.Time.Add(alertsdomain.CandidateTTL)
	if !now.Before(expires) {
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
	var candidate dispatchCandidate
	if json.Unmarshal(row.Payload, &candidate) != nil || candidate.RuleID == "" {
		return mark("unknown")
	}
	rule, err := query.GetRule(ctx, q.GetRuleParams{AccountID: uid(accountID), RuleID: uid(candidate.RuleID)})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return mark("dropped")
		}
		return "", errUnavailable()
	}
	if rule.Deleted || !rule.Enabled || candidate.RuleRevision != rule.Revision {
		return mark("dropped")
	}
	if s.Paid != nil {
		if err = s.Paid(ctx, tx, accountID); err != nil {
			return wait(now.Add(lapsedRetry))
		}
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
		}
		return wait(nextOpen(open, from, expires))
	}
	if fresh, err := s.recheckPrice(ctx, query, parsed, candidate, now); err != nil {
		return "", err
	} else if !fresh {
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
	return last.Time.Add(time.Duration(rule.Schedule.CooldownHours) * time.Hour), nil
}

// recheckPrice reads the candidate's station again: the price must still be the
// public current one, with the same amount (B-BR-PR33).
func (s *Store) recheckPrice(ctx context.Context, query *q.Queries, rule alertsdomain.Rule, candidate dispatchCandidate, now time.Time) (bool, error) {
	for _, key := range priceKeys(rule) {
		if string(key.source) != candidate.Source {
			continue
		}
		key.hours = []int64{0}
		prices, err := s.snapshotPrices(ctx, query, key, []pgtype.UUID{uid(candidate.StationID)}, now)
		if err != nil {
			return false, err
		}
		for _, price := range prices {
			if price.ID == candidate.PriceID && price.Price.Milli == candidate.Milli {
				return true, nil
			}
		}
	}
	return false, nil
}

var _ application.DispatchStore = (*Store)(nil)
