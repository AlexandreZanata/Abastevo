package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	qcoins "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/coins"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// Decide applies a decision of the team in the caller's transaction
// (B-BR-COIN-13). An approved visit keeps waiting for its release; a closed
// visit never reopens.
func (s *Store) Decide(ctx context.Context, tx pgx.Tx, d app.Decision, now time.Time) (app.DecisionResult, error) {
	result, err := decide(ctx, qcoins.New(tx), d, now)
	if err != nil {
		return app.DecisionResult{}, known(err)
	}
	return result, nil
}

func decide(ctx context.Context, q *qcoins.Queries, d app.Decision, now time.Time) (app.DecisionResult, error) {
	missing := func(err error) error {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return err
	}
	owner, err := q.VisitOwner(ctx, uid(d.VisitID))
	if err != nil {
		return app.DecisionResult{}, missing(err)
	}
	account := idText(owner)
	if account == d.ReviewerAccountID {
		return app.DecisionResult{}, domain.ErrOwnVisit
	}
	if _, err := q.LockAnyOwner(ctx, owner); err != nil {
		return app.DecisionResult{}, missing(err)
	}
	visit, err := q.LockVisit(ctx, qcoins.LockVisitParams{ID: uid(d.VisitID), AccountID: owner})
	if err != nil {
		return app.DecisionResult{}, missing(err)
	}
	if visit.State != string(domain.Pending) {
		return app.DecisionResult{}, domain.ErrVisitClosed
	}
	result := app.DecisionResult{AccountID: account}
	if d.Action == app.Approve {
		// Nobody can compare the prices with a photo that is gone.
		if visit.ReviewState != string(domain.ReviewWaiting) || !now.Before(visit.ReviewDeadline.Time) {
			return app.DecisionResult{}, domain.ErrReviewNotReady
		}
		if stored, err := q.PhotoStored(ctx, qcoins.PhotoStoredParams{CaptureID: visit.CaptureID, Now: stamp(now)}); err != nil {
			return app.DecisionResult{}, err
		} else if !stored {
			return app.DecisionResult{}, domain.ErrReviewNotReady
		}
		return result, one(q.ApproveVisit(ctx, qcoins.ApproveVisitParams{ID: visit.ID, DecidedBy: d.Reviewer, Now: stamp(now)}))
	}
	reason, review := domain.ReasonRejected, domain.ReviewRejected
	if d.Action == app.Fraud {
		reason, review = domain.ReasonFraud, domain.ReviewFraud
	}
	if err := one(q.RefuseVisit(ctx, qcoins.RefuseVisitParams{
		ID: visit.ID, Reason: string(reason), ReviewState: string(review), DecidedBy: d.Reviewer, Now: stamp(now),
	})); err != nil {
		return app.DecisionResult{}, err
	}
	result.ClosedVisits = 1
	if d.Action != app.Fraud {
		return result, nil
	}
	others, err := q.CloseVisitsForFraud(ctx, qcoins.CloseVisitsForFraudParams{AccountID: owner, Now: stamp(now)})
	if err != nil {
		return app.DecisionResult{}, err
	}
	result.ClosedVisits += int(others)
	member, err := q.Member(ctx, owner)
	if err != nil {
		return app.DecisionResult{}, err
	}
	if member.Balance > 0 {
		result.ReversedCoins = int(member.Balance)
		if _, err := addEntry(ctx, q, account, qcoins.InsertLedgerEntryParams{Kind: app.KindReversal, Coins: -member.Balance, VisitID: visit.ID}, now); err != nil {
			return app.DecisionResult{}, err
		}
	}
	held := newSuspension(now, d.SuspendDays, domain.SuspendedForFraud).Longest(suspension(member), now)
	result.Suspended, result.SuspendedUntil = true, optional(held.Until)
	return result, saveSuspension(ctx, q, account, held, now)
}

func newSuspension(now time.Time, days int, reason string) domain.Suspension {
	held := domain.Suspension{From: now, Reason: reason}
	if days > 0 {
		held.Until = now.Add(time.Duration(days) * 24 * time.Hour)
	}
	return held
}

func saveSuspension(ctx context.Context, q *qcoins.Queries, accountID string, held domain.Suspension, now time.Time) error {
	return q.SaveSuspension(ctx, qcoins.SaveSuspensionParams{
		SuspendedAt: stamp(held.From), SuspendedUntil: stamp(held.Until), SuspensionReason: text(held.Reason), Now: stamp(now), AccountID: uid(accountID),
	})
}

// SetSuspension replaces or lifts the suspension of an account that joined at
// some time. Nobody changes their own.
func (s *Store) SetSuspension(ctx context.Context, tx pgx.Tx, c app.SuspensionChange, now time.Time) error {
	q := qcoins.New(tx)
	if c.AccountID == c.ReviewerAccountID {
		return domain.ErrOwnVisit
	}
	if _, err := q.LockAnyOwner(ctx, uid(c.AccountID)); errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	} else if err != nil {
		return known(err)
	}
	row, found, err := member(ctx, q, c.AccountID)
	if err != nil {
		return known(err)
	}
	if !found {
		return domain.ErrNotFound
	}
	held := suspension(row)
	if c.Lift {
		held = held.Lifted(now)
	} else {
		held = newSuspension(now, c.Days, domain.SuspendedByTeam).Replacing(held, now)
	}
	return known(saveSuspension(ctx, q, c.AccountID, held, now))
}
