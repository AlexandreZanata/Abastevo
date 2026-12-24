package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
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
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return application.EvaluateResult{}, errUnavailable()
	}
	defer rollback(tx)
	if s.Paid != nil {
		if err = s.Paid(ctx, tx, accountID); err != nil {
			return application.EvaluateResult{}, err
		}
	}
	query := q.New(tx)
	stored, err := query.GetRule(ctx, q.GetRuleParams{AccountID: uid(accountID), RuleID: uid(ruleID)})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return application.EvaluateResult{}, errNotFound()
		}
		return application.EvaluateResult{}, errUnavailable()
	}
	if stored.Deleted || !stored.Enabled {
		return application.EvaluateResult{}, errNotFound()
	}
	rule, _, err := parseRule(stored.Payload)
	if err != nil {
		return application.EvaluateResult{}, errUnavailable()
	}
	if len(rule.Target.StationIDs) == 0 {
		return application.EvaluateResult{}, nil
	}
	stationIDs, next := stationPage(rule.Target.StationIDs, afterStationID, limit)
	candidates := 0
	for _, key := range priceKeys(rule) {
		prices, err := s.snapshotPrices(ctx, query, key, stationIDs, now)
		if err != nil {
			return application.EvaluateResult{}, err
		}
		for _, price := range prices {
			matched, _ := alertsdomain.Evaluate(rule, price.Price, func(p alertsdomain.Predicate) *alertsdomain.Price { return price.Baselines[p.BaselineHours] }, now, nil)
			if !matched {
				continue
			}
			dedupe := accountID + "|" + ruleID + "|" + strconv.FormatInt(stored.Revision, 10) + "|" + string(key.source) + "|" + price.StationID + "|" + string(key.fuel) + "|" + string(key.unit) + "|" + string(key.condition) + "|" + price.ID
			inboxID := deterministicInboxID(dedupe)
			payload, _ := json.Marshal(map[string]any{"rule_id": ruleID, "rule_revision": stored.Revision, "source": string(key.source), "station_id": price.StationID, "price_id": price.ID, "milli": price.Price.Milli, "at": price.Price.At.Format(time.RFC3339), "dedupe": dedupe})
			n, err := query.InsertInboxCandidate(ctx, q.InsertInboxCandidateParams{AccountID: uid(accountID), InboxID: uid(inboxID), RuleID: uid(ruleID), Payload: payload, Now: pgTimestamptz(now)})
			if err != nil {
				return application.EvaluateResult{}, errUnavailable()
			}
			if n > 0 {
				candidates++
			}
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return application.EvaluateResult{}, errUnavailable()
	}
	return application.EvaluateResult{Candidates: candidates, NextCursor: next}, nil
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
	Baselines map[int64]*alertsdomain.Price // by baseline_hours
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
		add := func(id, station string, milli int64, at time.Time, baseMilli int64, baseAt time.Time) {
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
		}
		if key.source == alertsdomain.Community {
			rows, err := query.CommunityPrices(ctx, q.CommunityPricesParams{Stations: stations, FuelProduct: string(key.fuel), Unit: string(key.unit), ConditionKind: string(key.condition), Now: pgTimestamptz(now), BaselineHours: int32(hours), SlackHours: int32(alertsdomain.CommunityBaselineSlack / time.Hour), WindowHours: int32(alertsdomain.CommunityBaselineWindow / time.Hour), RowLimit: priceRows})
			if err != nil {
				return nil, errUnavailable()
			}
			for _, row := range rows {
				add(idString(row.ObservationID), idString(row.StationID), row.AmountMilliBrl, row.PricedAt.Time, row.BaselineMilliBrl, row.BaselineAt.Time)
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
