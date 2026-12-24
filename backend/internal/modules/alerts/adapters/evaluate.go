package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/alerts"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	alertsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func deterministicInboxID(dedupe string) string {
	sum := sha256.Sum256([]byte(dedupe))
	var b [16]byte
	copy(b[:], sum[:16])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	hexed := hex.EncodeToString(b[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" + hexed[16:20] + "-" + hexed[20:32]
}

func (s *Store) Evaluate(ctx context.Context, accountID, ruleID, afterStationID string, limit int, now time.Time) (application.EvaluateResult, error) {
	if !validID(ruleID) || limit < 1 || limit > 100 || now.IsZero() {
		return application.EvaluateResult{}, errInvalid()
	}
	if afterStationID != "" && !validID(afterStationID) {
		return application.EvaluateResult{}, errInvalid()
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	found, next, err := s.readMatches(ctx, accountID, ruleID, afterStationID, limit, now)
	if err != nil || found == nil {
		return application.EvaluateResult{NextCursor: next}, err
	}
	candidates, err := s.record(ctx, found, now)
	if err != nil {
		return application.EvaluateResult{}, err
	}
	return application.EvaluateResult{Candidates: candidates, NextCursor: next}, nil
}

// matches is what one evaluation read of a rule.
type matches struct {
	accountID, ruleID string
	revision, content int64
	cooling           bool
	prices            []matchedPrice
}

type matchedPrice struct {
	key     priceKey
	price   *snapshotPrice
	matched bool
}

// readMatches reads the rule, its prices and what it already said without any
// row lock, and returns nil if there is nothing to record.
func (s *Store) readMatches(ctx context.Context, accountID, ruleID, afterStationID string, limit int, now time.Time) (*matches, string, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, "", errUnavailable()
	}
	defer rollback(tx)
	query := q.New(tx)
	stored, err := query.ReadRule(ctx, q.ReadRuleParams{AccountID: uid(accountID), RuleID: uid(ruleID)})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", errNotFound()
		}
		return nil, "", errUnavailable()
	}
	if stored.Deleted || !stored.Enabled {
		return nil, "", errNotFound()
	}
	rule, _, err := parseRule(stored.Payload)
	if err != nil {
		return nil, "", errUnavailable()
	}
	// The schedule is judged at the next instant the rule may deliver.
	at, due := dueAt(rule, now)
	if !due || len(rule.Target.StationIDs) == 0 {
		return nil, "", nil
	}
	stationIDs, next := stationPage(rule.Target.StationIDs, afterStationID, limit)
	found := &matches{accountID: accountID, ruleID: ruleID, revision: stored.Revision, content: stored.ContentRevision}
	cooled, err := s.cooledUntil(ctx, query, accountID, ruleID, rule)
	if err != nil {
		return nil, "", err
	}
	// The cooldown is judged at the next instant the rule may deliver, not at
	// this one: it may end before the window closes (B-BR-PR33).
	if cooled.After(now) {
		limit := now.Add(alertsdomain.DueLookahead)
		found.cooling = !nextOpen(dispatchWindow(rule), cooled, limit).Before(limit)
	}
	for _, key := range priceKeys(rule) {
		prices, err := s.snapshotPrices(ctx, query, key, stationIDs, now)
		if err != nil {
			return nil, "", err
		}
		for _, price := range prices {
			matched, _ := alertsdomain.Evaluate(rule, price.Price, price.baseline, at, nil)
			// A community price is remembered also when it stops matching.
			if matched || key.source == alertsdomain.Community {
				found.prices = append(found.prices, matchedPrice{key: key, price: price, matched: matched})
			}
		}
	}
	if len(found.prices) == 0 {
		return nil, next, nil
	}
	changes, err := s.changes(ctx, query, found, now)
	if err != nil || len(changes) == 0 {
		return nil, next, err
	}
	return found, next, nil
}

// record writes what changed, locking the account and then the rule.
func (s *Store) record(ctx context.Context, found *matches, now time.Time) (int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, errUnavailable()
	}
	defer rollback(tx)
	if s.Paid != nil {
		if err = s.Paid(ctx, tx, found.accountID); err != nil {
			return 0, err
		}
	}
	if err = lockActiveAlertOwner(ctx, tx, found.accountID); err != nil {
		return 0, err
	}
	query := q.New(tx)
	stored, err := query.GetRule(ctx, q.GetRuleParams{AccountID: uid(found.accountID), RuleID: uid(found.ruleID)})
	if err != nil {
		return 0, errUnavailable()
	}
	// Edited since it was read: the next pass evaluates the new rule.
	if stored.Deleted || !stored.Enabled || stored.Revision != found.revision {
		return 0, nil
	}
	changes, err := s.changes(ctx, query, found, now)
	if err != nil {
		return 0, err
	}
	candidates := 0
	for _, c := range changes {
		if c.patch != nil {
			if err = query.PatchInbox(ctx, q.PatchInboxParams{AccountID: uid(found.accountID), InboxID: uid(c.inboxID), Patch: c.patch}); err != nil {
				return 0, errUnavailable()
			}
			continue
		}
		n, err := query.InsertInboxCandidate(ctx, q.InsertInboxCandidateParams{AccountID: uid(found.accountID), InboxID: uid(c.inboxID), RuleID: uid(found.ruleID), Payload: c.candidate, Now: pgTimestamptz(now)})
		if err != nil {
			return 0, errUnavailable()
		}
		candidates += int(n)
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, errUnavailable()
	}
	return candidates, nil
}

// change is one write: a candidate to add or revive, or a patch of an item.
type change struct {
	inboxID          string
	candidate, patch []byte
}

type inboxState struct {
	Series string    `json:"series"`
	Milli  int64     `json:"milli"`
	At     time.Time `json:"at"`
	Seen   time.Time `json:"seen"` // the newest report the item covers
	Until  time.Time `json:"until"`
	Ended  bool      `json:"ended"`
}

type delivery struct{ at, seen time.Time }

// news tells whether the report was made after that delivery and after what it
// covered; anything is news if there was none.
func (d delivery) news(report time.Time) bool {
	return report.After(d.at) && report.After(d.seen)
}

// said is the latest inbox item of one amount of a community price series.
type said struct {
	inboxState
	inboxID, status string
	dispatched      time.Time // zero while it was never delivered
	// delivered is the last delivery of the series and amount by any item.
	delivered delivery
}

// news tells whether the report was made after everything the item stands for.
func (i *said) news(report time.Time) bool {
	return report.After(i.dispatched) && report.After(i.Seen) && report.After(i.At)
}

// changes compares the prices with what the rule already said (B-BR-PR33).
func (s *Store) changes(ctx context.Context, query *q.Queries, found *matches, now time.Time) ([]change, error) {
	rows, err := query.RuleItems(ctx, q.RuleItemsParams{AccountID: uid(found.accountID), RuleID: uid(found.ruleID)})
	if err != nil {
		return nil, errUnavailable()
	}
	status := map[string]string{}
	series := map[string][]*said{}
	for _, row := range rows {
		item := &said{inboxID: idString(row.InboxID), status: row.Status, dispatched: row.DispatchedAt.Time,
			delivered: delivery{at: row.DeliveredAt.Time, seen: row.DeliveredSeen.Time}}
		status[item.inboxID] = row.Status
		// An unreadable timestamp leaves the other fields usable.
		_ = json.Unmarshal(row.Payload, &item.inboxState)
		if item.Series != "" {
			series[item.Series] = append(series[item.Series], item)
		}
	}
	out := []change{}
	patch := func(inboxID string, fields map[string]any) {
		recorded, _ := json.Marshal(fields)
		out = append(out, change{inboxID: inboxID, patch: recorded})
	}
	end := func(item *said) {
		if !item.Ended {
			patch(item.inboxID, map[string]any{"ended": true})
		}
	}
	for _, m := range found.prices {
		key, price := m.key, m.price
		// The account is the key of the row and is not repeated in the payload.
		name := strings.Join([]string{found.ruleID, strconv.FormatInt(found.content, 10), string(key.source), price.StationID, string(key.fuel), string(key.unit), string(key.condition), price.Qualifier}, "|")
		amount := strconv.FormatInt(price.Price.Milli, 10)
		payload := map[string]any{"rule_id": found.ruleID, "rule_revision": found.revision, "source": string(key.source), "station_id": price.StationID,
			"fuel": string(key.fuel), "unit": string(key.unit), "condition": string(key.condition), "qualifier": price.Qualifier,
			"price_id": price.ID, "milli": price.Price.Milli, "at": price.Price.At.Format(time.RFC3339)}
		add := func(inboxID, dedupe string) {
			payload["dedupe"] = dedupe
			recorded, _ := json.Marshal(payload)
			out = append(out, change{inboxID: inboxID, candidate: recorded})
		}
		if key.source != alertsdomain.Community {
			dedupe := name + "|" + price.Price.At.Format(time.DateOnly) + "|" + amount
			id := deterministicInboxID(dedupe)
			if was, known := status[id]; (!known || was == "dropped") && !found.cooling {
				add(id, dedupe)
			}
			continue
		}
		payload["series"], payload["until"], payload["seen"] = name, price.Expires, price.Price.At
		var item *said
		for _, other := range series[name] {
			if other.Milli == price.Price.Milli {
				item = other
			} else {
				end(other)
			}
		}
		fresh := func() {
			if !found.cooling {
				add(deterministicInboxID(name+"|"+amount+"|"+now.Format(time.RFC3339Nano)), name+"|"+amount)
			}
		}
		switch {
		case !m.matched:
			if item != nil {
				end(item)
			}
		case item == nil:
			fresh()
		case item.status == "dropped":
			// Never delivered: the same item returns, unless an earlier item
			// already delivered this report.
			if !found.cooling && item.delivered.news(price.Price.At) {
				add(item.inboxID, name+"|"+amount)
			}
		case item.status == "evaluated":
			// It still waits: it stands for the price again.
			if (item.Ended && item.delivered.news(price.Price.At)) || (!item.Ended && price.Expires.After(item.Until)) {
				patch(item.inboxID, map[string]any{"ended": false, "until": price.Expires, "seen": price.Price.At,
					"price_id": price.ID, "at": payload["at"]})
			}
		default:
			current := !item.Ended
			if current && now.After(item.Until) {
				if current, err = s.stayedCurrent(ctx, query, key, price, item.Until, now); err != nil {
					return nil, err
				}
			}
			switch {
			case current:
				if price.Expires.After(item.Until) {
					patch(item.inboxID, map[string]any{"until": price.Expires, "seen": price.Price.At})
				}
			default:
				end(item)
				if item.news(price.Price.At) {
					fresh()
				}
			}
		}
	}
	return out, nil
}

func (s *Store) stayedCurrent(ctx context.Context, query *q.Queries, key priceKey, price *snapshotPrice, until, now time.Time) (bool, error) {
	window := alertsdomain.CommunityBaselineWindow
	stayed, err := query.PriceStayedCurrent(ctx, q.PriceStayedCurrentParams{StationID: uid(price.StationID), FuelProduct: string(key.fuel), Unit: string(key.unit),
		ConditionKind: string(key.condition), QualifierKey: price.Qualifier, AmountMilliBrl: price.Price.Milli,
		Since: pgTimestamptz(until.Add(-window)), Now: pgTimestamptz(now), WindowHours: int32(window / time.Hour)})
	if err != nil {
		return false, errUnavailable()
	}
	return stayed, nil
}

// stationPage returns at most limit stations of the rule after the cursor, in
// id order, and the cursor of the following page if there is one.
func stationPage(all []string, after string, limit int) ([]pgtype.UUID, string) {
	stations := slices.Clone(all)
	slices.Sort(stations)
	stations = slices.DeleteFunc(stations, func(id string) bool { return id <= after })
	next := ""
	if len(stations) > limit {
		stations, next = stations[:limit], stations[limit-1]
	}
	ids := make([]pgtype.UUID, 0, len(stations))
	for _, station := range stations {
		ids = append(ids, uid(station))
	}
	return ids, next
}

// priceKey is one comparable price of a station and the baselines its change
// predicates need (B-BR-PR30).
type priceKey struct {
	source    alertsdomain.Source
	fuel      kernel.Product
	unit      kernel.Unit
	condition kernel.ConditionKind
	hours     []int64
}

func priceKeys(rule alertsdomain.Rule) []priceKey {
	keys := []priceKey{}
	for _, p := range rule.Predicates {
		i := slices.IndexFunc(keys, func(k priceKey) bool {
			return k.source == p.Source && k.fuel == p.Fuel && k.unit == p.Unit && k.condition == p.Condition
		})
		if i < 0 {
			keys = append(keys, priceKey{source: p.Source, fuel: p.Fuel, unit: p.Unit, condition: p.Condition})
			i = len(keys) - 1
		}
		if !slices.Contains(keys[i].hours, p.BaselineHours) {
			keys[i].hours = append(keys[i].hours, p.BaselineHours)
		}
	}
	return keys
}

type snapshotPrice struct {
	ID        string
	StationID string
	Price     alertsdomain.Price
	Qualifier string
	Expires   time.Time                     // community prices only
	Baselines map[int64]*alertsdomain.Price // by baseline_hours
}

func (p *snapshotPrice) baseline(predicate alertsdomain.Predicate) *alertsdomain.Price {
	return p.Baselines[predicate.BaselineHours]
}

// priceRows bounds one read: ten stations with every payment qualifier.
const priceRows = 100

// snapshotPrices reads the current public price of the key at each station,
// once for every distinct baseline_hours of its predicates (three at most).
func (s *Store) snapshotPrices(ctx context.Context, query *q.Queries, key priceKey, stations []pgtype.UUID, now time.Time) ([]*snapshotPrice, error) {
	out := []*snapshotPrice{}
	byID := map[string]*snapshotPrice{}
	for _, hours := range key.hours {
		// A read with a baseline returns the current price too, so the threshold
		// predicates of the key (hours 0) need none of their own.
		if hours == 0 && len(key.hours) > 1 {
			continue
		}
		add := func(id, station string, milli int64, at time.Time, baseMilli int64, baseAt time.Time) *snapshotPrice {
			found := byID[id]
			if found == nil {
				found = &snapshotPrice{ID: id, StationID: station, Baselines: map[int64]*alertsdomain.Price{},
					Price: alertsdomain.Price{Source: key.source, Fuel: key.fuel, Unit: key.unit, Condition: key.condition, Milli: milli, At: at}}
				byID[id] = found
				out = append(out, found)
			}
			if baseMilli > 0 {
				base := found.Price
				base.Milli, base.At = baseMilli, baseAt
				found.Baselines[hours] = &base
			}
			return found
		}
		if key.source == alertsdomain.Community {
			rows, err := query.CommunityPrices(ctx, q.CommunityPricesParams{Stations: stations, FuelProduct: string(key.fuel), Unit: string(key.unit), ConditionKind: string(key.condition), Now: pgTimestamptz(now), BaselineHours: int32(hours), SlackHours: int32(alertsdomain.CommunityBaselineSlack / time.Hour), WindowHours: int32(alertsdomain.CommunityBaselineWindow / time.Hour), RowLimit: priceRows})
			if err != nil {
				return nil, errUnavailable()
			}
			for _, row := range rows {
				price := add(idString(row.ObservationID), idString(row.StationID), row.AmountMilliBrl, row.PricedAt.Time, row.BaselineMilliBrl, row.BaselineAt.Time)
				price.Qualifier, price.Expires = row.QualifierKey, row.ExpiresAt.Time
			}
			continue
		}
		// ANP prices are standard prices (B-BR-PR30).
		if key.condition != kernel.Standard {
			break
		}
		rows, err := query.OfficialPrices(ctx, q.OfficialPricesParams{Stations: stations, FuelProduct: string(key.fuel), Unit: string(key.unit), Since: pgDate(now.Add(-alertsdomain.OfficialFreshness)), Today: pgDate(now), BaselineDays: int32((hours + 23) / 24), SlackDays: int32(alertsdomain.OfficialBaselineSlack / (24 * time.Hour))})
		if err != nil {
			return nil, errUnavailable()
		}
		for _, row := range rows {
			add(idString(row.PriceID), idString(row.StationID), row.AmountMilliBrl, noon(row.CollectedOn.Time), row.BaselineMilliBrl, noon(row.BaselineOn.Time))
		}
	}
	return out, nil
}

// noon places a survey collection date in the middle of its day in UTC.
func noon(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, time.UTC)
}

var _ application.EvaluateStore = (*Store)(nil)
