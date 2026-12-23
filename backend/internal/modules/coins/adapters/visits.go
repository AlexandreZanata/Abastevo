package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	qcoins "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/coins"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// RecordValidated creates the visit of a receipt, or keeps the one that its
// first validated price created. The savepoint keeps the caller's transaction
// usable after a failure.
func (s *Store) RecordValidated(ctx context.Context, tx pgx.Tx, observationID, visitID string, now time.Time) (bool, error) {
	created := false
	err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		q := qcoins.New(tx)
		receipt, err := q.ReceiptOfObservation(ctx, qcoins.ReceiptOfObservationParams{
			ObservationID: uid(observationID), CleanupMargin: pgtype.Interval{Microseconds: domain.PhotoCleanupMargin.Microseconds(), Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// A deletion that commits first leaves nothing to add a visit to.
		if _, err := q.LockOwner(ctx, receipt.AccountID); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		at := receipt.ReceivedAt.Time
		day, _ := domain.CoinDay(at)
		week, _ := domain.CoinWeek(at)
		rows, err := q.InsertVisit(ctx, qcoins.InsertVisitParams{
			ID: uid(visitID), AccountID: receipt.AccountID, CaptureID: receipt.CaptureID, StationID: receipt.StationID,
			ReceivedAt: receipt.ReceivedAt, CoinDay: date(day), CoinWeek: date(week), Presence: receipt.Presence,
			ExternalCamera: receipt.ExternalCamera, ReviewDeadline: receipt.ReviewDeadline,
			SettleAfter: stamp(now.Add(domain.SettleDelay)), ReleaseAt: stamp(at.Add(domain.ReleaseDelay)),
		})
		created = rows == 1
		return err
	})
	if err != nil {
		return false, known(err)
	}
	return created, nil
}

// sweep runs fn for each visit in its own transaction, holding the account
// lock. An account that another command holds is skipped until the next pass.
// One failed visit does not stop the others.
func (s *Store) sweep(ctx context.Context, visits [][2]pgtype.UUID, anyStatus bool, fn func(context.Context, *qcoins.Queries, qcoins.CoinVisit) error) error {
	var failures []error
	for _, v := range visits {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, domain.ErrUnavailable)...)
		}
		if err := s.sweepOne(ctx, v[0], v[1], anyStatus, fn); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *Store) sweepOne(ctx context.Context, visitID, accountID pgtype.UUID, anyStatus bool, fn func(context.Context, *qcoins.Queries, qcoins.CoinVisit) error) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	return known(pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := qcoins.New(tx)
		lock := q.TryLockOwner
		if anyStatus {
			lock = q.TryLockAnyOwner
		}
		if _, err := lock(ctx, accountID); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		visit, err := q.LockVisit(ctx, qcoins.LockVisitParams{ID: visitID, AccountID: accountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return fn(ctx, q, visit)
	}))
}

func (s *Store) usable() bool { return s != nil && s.Pool != nil }

// one turns the row count of a guarded update into an error: under the locks
// the state cannot change, so anything but one row is a defect.
func one(rows int64, err error) error {
	if err == nil && rows != 1 {
		return errors.New("coins: guarded update changed no visit")
	}
	return err
}

// Settle decides every open visit whose ten minutes passed (B-BR-COIN-08).
func (s *Store) Settle(ctx context.Context, now time.Time, batch int, sampled func() bool) (int, error) {
	if !s.usable() {
		return 0, domain.ErrUnavailable
	}
	rows, err := qcoins.New(s.Pool).VisitsToSettle(ctx, qcoins.VisitsToSettleParams{Now: stamp(now), RowLimit: int32(batch)})
	if err != nil {
		return 0, domain.ErrUnavailable
	}
	visits := make([][2]pgtype.UUID, 0, len(rows))
	for _, r := range rows {
		visits = append(visits, [2]pgtype.UUID{r.ID, r.AccountID})
	}
	settled := 0
	err = s.sweep(ctx, visits, false, func(ctx context.Context, q *qcoins.Queries, v qcoins.CoinVisit) error {
		if v.State != string(domain.Open) || v.SettleAfter.Time.After(now) {
			return nil
		}
		facts, err := visitFacts(ctx, q, v, now)
		if err != nil {
			return err
		}
		facts.Sampled = sampled()
		if err := saveSettlement(ctx, q, v, domain.Settle(facts), now); err != nil {
			return err
		}
		settled++
		return nil
	})
	return settled, err
}

func saveSettlement(ctx context.Context, q *qcoins.Queries, v qcoins.CoinVisit, out domain.Settlement, now time.Time) error {
	flags := make([]string, 0, len(out.Flags))
	for _, flag := range out.Flags {
		flags = append(flags, string(flag))
	}
	if out.Coins == 0 {
		return one(q.SettleClosed(ctx, qcoins.SettleClosedParams{ID: v.ID, Reason: string(out.Reason), Flags: flags, Now: stamp(now)}))
	}
	review := domain.ReviewNone
	if out.Review {
		review = domain.ReviewWaiting
	}
	return one(q.SettlePending(ctx, qcoins.SettlePendingParams{
		ID: v.ID, Coins: int32(out.Coins), Flags: flags, ReviewState: string(review), Now: stamp(now),
	}))
}

// visitFacts gathers what the settlement needs from the modules that own it.
func visitFacts(ctx context.Context, q *qcoins.Queries, v qcoins.CoinVisit, now time.Time) (domain.VisitFacts, error) {
	facts := domain.VisitFacts{
		Owner: idText(v.AccountID), ReceivedAt: v.ReceivedAt.Time, Presence: domain.Presence(v.Presence), ExternalCamera: v.ExternalCamera,
	}
	prices, err := q.VisitPrices(ctx, v.CaptureID)
	if err != nil {
		return facts, err
	}
	for _, p := range prices {
		facts.Prices = append(facts.Prices, domain.Price{
			Key: domain.PriceKey{Product: p.FuelProduct, Unit: p.Unit, Condition: p.ConditionKind, Qualifier: p.QualifierKey}, AmountMilli: p.AmountMilliBrl,
		})
		facts.UnusualPrice = facts.UnusualPrice || p.Unusual
	}
	reports, err := q.EarlierReports(ctx, qcoins.EarlierReportsParams{
		StationID: v.StationID, ReceivedAt: v.ReceivedAt, Since: stamp(v.ReceivedAt.Time.Add(-domain.StationStaleAfter)), CaptureID: v.CaptureID,
	})
	if err != nil {
		return facts, err
	}
	for _, r := range reports {
		facts.Reports = append(facts.Reports, domain.Report{
			Price: domain.Price{
				Key: domain.PriceKey{Product: r.FuelProduct, Unit: r.Unit, Condition: r.ConditionKind, Qualifier: r.QualifierKey}, AmountMilli: r.AmountMilliBrl,
			},
			At: r.ReceivedAt.Time, Reporter: r.Reporter, Account: r.HasAccount, Photo: r.HasPhoto,
		})
	}
	standing, err := q.VisitStanding(ctx, qcoins.VisitStandingParams{
		AccountID: v.AccountID, StationID: v.StationID, CaptureID: v.CaptureID, SimilarBits: domain.SimilarPhotoBits,
	})
	if err != nil {
		return facts, err
	}
	facts.OwnStation, facts.Blocked, facts.SimilarPhoto = standing.OwnStation, standing.Blocked, standing.SimilarPhoto
	member, err := q.Member(ctx, v.AccountID)
	if err != nil {
		return facts, err
	}
	held := suspension(member)
	facts.Suspended = held.InForce(now) || held.Covers(v.ReceivedAt.Time)
	usage, err := q.Usage(ctx, qcoins.UsageParams{CoinDay: v.CoinDay, StationID: v.StationID, AccountID: v.AccountID, CoinWeek: v.CoinWeek})
	if err != nil {
		return facts, err
	}
	facts.Usage = domain.Usage{
		Day: int(usage.DayVisits), StationDay: int(usage.StationDayVisits), StationWeek: int(usage.StationWeekVisits), WeekCoins: int(usage.WeekCoins),
	}
	totals, err := q.VisitTotals(ctx, v.AccountID)
	facts.ApprovedVisits = int(totals.ApprovedVisits)
	return facts, err
}

// Release credits or closes the pending visits that may move now.
func (s *Store) Release(ctx context.Context, now time.Time, batch int) (app.ReleaseResult, error) {
	var result app.ReleaseResult
	if !s.usable() {
		return result, domain.ErrUnavailable
	}
	rows, err := qcoins.New(s.Pool).PendingVisits(ctx, qcoins.PendingVisitsParams{Now: stamp(now), RowLimit: int32(batch)})
	if err != nil {
		return result, domain.ErrUnavailable
	}
	visits := make([][2]pgtype.UUID, 0, len(rows))
	for _, r := range rows {
		visits = append(visits, [2]pgtype.UUID{r.ID, r.AccountID})
	}
	err = s.sweep(ctx, visits, false, func(ctx context.Context, q *qcoins.Queries, v qcoins.CoinVisit) error {
		step, err := releaseOne(ctx, q, v, now)
		if err != nil {
			return err
		}
		if step.ReviewEnded {
			result.ReviewsEnded++
		}
		if step.Close {
			result.Closed++
		}
		if step.Credit {
			result.Credited++
		}
		return nil
	})
	return result, err
}

// releaseOne reads the facts again under the locks and applies the step.
func releaseOne(ctx context.Context, q *qcoins.Queries, v qcoins.CoinVisit, now time.Time) (domain.Step, error) {
	rows, err := q.PendingVisits(ctx, qcoins.PendingVisitsParams{Now: stamp(now), OnlyVisit: v.ID, RowLimit: 1})
	if err != nil || len(rows) == 0 {
		return domain.Step{}, err
	}
	row := rows[0]
	facts := domain.PendingFacts{
		Review: domain.ReviewState(row.ReviewState), ReviewDeadline: row.ReviewDeadline.Time, ReceivedAt: row.ReceivedAt.Time, ReleaseAt: row.ReleaseAt.Time,
		PricesLeft: int(row.PricesLeft), Disputed: row.Disputed, Confirmed: row.Confirmed, Suspended: row.Suspended, Blocked: row.Blocked,
	}
	for _, flag := range row.Flags {
		facts.Flags = append(facts.Flags, domain.Flag(flag))
	}
	step := domain.Release(facts, now)
	if step.Close {
		return step, one(q.CloseVisit(ctx, qcoins.CloseVisitParams{ID: v.ID, Reason: string(step.Reason), Now: stamp(now)}))
	}
	if step.ReviewEnded {
		if err := one(q.EndReview(ctx, v.ID)); err != nil {
			return domain.Step{}, err
		}
	}
	if !step.Credit {
		return step, nil
	}
	if err := one(q.CreditVisit(ctx, qcoins.CreditVisitParams{ID: v.ID, Now: stamp(now), Confirmed: row.Confirmed})); err != nil {
		return domain.Step{}, err
	}
	_, err = addEntry(ctx, q, idText(v.AccountID), qcoins.InsertLedgerEntryParams{Kind: app.KindEarn, Coins: row.Coins, VisitID: v.ID}, now)
	return step, err
}

// Forget removes the station and the receipt from old visits (B-BR-COIN-20).
// A visit that still waits at that age closes with zero coins first, because
// nothing can be decided about it without them.
func (s *Store) Forget(ctx context.Context, now time.Time, batch int) (int, error) {
	if !s.usable() {
		return 0, domain.ErrUnavailable
	}
	cutoff := stamp(now.Add(-domain.Retention))
	q := qcoins.New(s.Pool)
	rows, err := q.VisitsPastRetention(ctx, qcoins.VisitsPastRetentionParams{Cutoff: cutoff, RowLimit: int32(batch)})
	if err != nil {
		return 0, domain.ErrUnavailable
	}
	visits := make([][2]pgtype.UUID, 0, len(rows))
	for _, r := range rows {
		visits = append(visits, [2]pgtype.UUID{r.ID, r.AccountID})
	}
	closed := s.sweep(ctx, visits, true, func(ctx context.Context, q *qcoins.Queries, v qcoins.CoinVisit) error {
		if v.State != string(domain.Open) && v.State != string(domain.Pending) {
			return nil
		}
		return one(q.CloseVisit(ctx, qcoins.CloseVisitParams{ID: v.ID, Reason: string(domain.ReasonExpired), Now: stamp(now)}))
	})
	forgotten, err := q.ForgetVisits(ctx, qcoins.ForgetVisitsParams{Cutoff: cutoff, RowLimit: int32(batch)})
	if err != nil {
		return 0, errors.Join(closed, domain.ErrUnavailable)
	}
	return int(forgotten), closed
}
