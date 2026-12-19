package adapters

import (
	"context"
	"errors"
	"time"

	qsub "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/subscription"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Rewarded-ad tickets and credits (B-BR-ADS-02..05, -10). Each command holds
// the owner's account row lock (LockOwner) before it reads the ledger, so
// issue and credit are serialized per account and the limits cannot be
// raced. Locks are always taken account first, then ticket.

var _ app.AdRewardStore = (*Store)(nil)

func adDate(day time.Time) pgtype.Date {
	return pgtype.Date{Time: day, Valid: true}
}

func adLedger(ctx context.Context, q *qsub.Queries, accountID string, now time.Time) (domain.AdLedger, error) {
	day, _ := domain.AdDay(now)
	counts, err := q.AdLedgerCounts(ctx, qsub.AdLedgerCountsParams{
		Day: adDate(day), Now: stamp(now), HourAgo: stamp(now.Add(-time.Hour)), AccountID: uid(accountID),
	})
	if err != nil {
		return domain.AdLedger{}, err
	}
	ledger := domain.AdLedger{CreditedToday: int(counts.CreditedToday), OpenTickets: int(counts.OpenTickets), IssuedLastHour: int(counts.IssuedLastHour)}
	until, err := q.AdBalance(ctx, uid(accountID))
	switch {
	case err == nil && until.Valid:
		ledger.EarnedUntil = until.Time.UTC()
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return domain.AdLedger{}, err
	}
	return ledger, nil
}

// adValidUntil reads the ad-earned end inside the caller's transaction.
func adValidUntil(ctx context.Context, tx pgx.Tx, accountID string) (time.Time, error) {
	until, err := qsub.New(tx).AdBalance(ctx, uid(accountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil || !until.Valid {
		return time.Time{}, err
	}
	return until.Time.UTC(), nil
}

func (s *Store) adTx(ctx context.Context) (context.Context, context.CancelFunc, pgx.Tx, error) {
	if s == nil || s.Pool == nil {
		return ctx, func() {}, nil, domain.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		cancel()
		return ctx, func() {}, nil, domain.ErrUnavailable
	}
	return ctx, cancel, tx, nil
}

// AdOffer reads the owner's offer and, when asked, one of the owner's own
// tickets; another account's ticket is not found.
func (s *Store) AdOffer(ctx context.Context, p app.Principal, ticketID string, policy domain.AdRewardPolicy, now time.Time, enabled bool) (domain.AdOffer, error) {
	ctx, cancel, tx, err := s.adTx(ctx)
	defer cancel()
	if err != nil {
		return domain.AdOffer{}, err
	}
	defer rollback(tx)
	q := qsub.New(tx)
	if err = s.authorize(ctx, q, p, true, false); err != nil {
		return domain.AdOffer{}, err
	}
	ledger, err := adLedger(ctx, q, p.AccountID, now)
	if err != nil {
		return domain.AdOffer{}, domain.ErrUnavailable
	}
	offer := policy.Offer(ledger, now, enabled)
	if ticketID != "" {
		row, err := q.OwnAdTicket(ctx, qsub.OwnAdTicketParams{ID: uid(ticketID), AccountID: uid(p.AccountID)})
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.AdOffer{}, domain.ErrNotFound
		}
		if err != nil {
			return domain.AdOffer{}, domain.ErrUnavailable
		}
		view := domain.AdTicketRecord{ID: idstr(row.ID), State: row.State, ExpiresAt: row.ExpiresAt.Time, CreditedMinutes: int(row.CreditedMinutes)}.View(now)
		offer.Ticket = &view
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.AdOffer{}, domain.ErrUnavailable
	}
	return offer, nil
}

// IssueAdTicket issues one ticket to a signed owner within the limits; the
// same operation ID returns the ticket it already issued.
func (s *Store) IssueAdTicket(ctx context.Context, p app.Principal, operationID, ticketID string, policy domain.AdRewardPolicy, now time.Time) (app.AdTicketIssue, error) {
	if !domain.ValidID(operationID) || !domain.ValidID(ticketID) || !policy.Valid() {
		return app.AdTicketIssue{}, domain.ErrInvalid
	}
	ctx, cancel, tx, err := s.adTx(ctx)
	defer cancel()
	if err != nil {
		return app.AdTicketIssue{}, err
	}
	defer rollback(tx)
	q := qsub.New(tx)
	if err = s.authorize(ctx, q, p, true, true); err != nil {
		return app.AdTicketIssue{}, err
	}
	issue := app.AdTicketIssue{TicketID: ticketID, ExpiresAt: now.Add(domain.AdTicketLifetime).UTC()}
	old, err := q.AdTicketByOperation(ctx, qsub.AdTicketByOperationParams{AccountID: uid(p.AccountID), OperationID: uid(operationID)})
	switch {
	case err == nil:
		issue = app.AdTicketIssue{TicketID: idstr(old.ID), ExpiresAt: old.ExpiresAt.Time.UTC(), Replayed: true}
	case !errors.Is(err, pgx.ErrNoRows):
		return app.AdTicketIssue{}, domain.ErrUnavailable
	default:
		if err = q.PruneAdTickets(ctx, qsub.PruneAdTicketsParams{AccountID: uid(p.AccountID), Before: stamp(now.Add(-domain.AdTicketRetention))}); err != nil {
			return app.AdTicketIssue{}, domain.ErrUnavailable
		}
		ledger, err := adLedger(ctx, q, p.AccountID, now)
		if err != nil {
			return app.AdTicketIssue{}, domain.ErrUnavailable
		}
		if reason := policy.Admission(ledger, now); reason != domain.AdOK {
			return app.AdTicketIssue{}, &app.AdRefusal{Reason: reason, RetryAt: adRetryAt(reason, ledger, policy, now)}
		}
		if err = q.InsertAdTicket(ctx, qsub.InsertAdTicketParams{
			ID: uid(ticketID), AccountID: uid(p.AccountID), OperationID: uid(operationID),
			IssuedAt: stamp(now), ExpiresAt: stamp(issue.ExpiresAt),
		}); err != nil {
			return app.AdTicketIssue{}, domain.ErrUnavailable
		}
	}
	ledger, err := adLedger(ctx, q, p.AccountID, now)
	if err != nil {
		return app.AdTicketIssue{}, domain.ErrUnavailable
	}
	issue.Offer = policy.Offer(ledger, now, true)
	if err = tx.Commit(ctx); err != nil {
		return app.AdTicketIssue{}, domain.ErrUnavailable
	}
	return issue, nil
}

// adRetryAt tells the app when a refused ticket may succeed.
func adRetryAt(reason domain.AdReason, ledger domain.AdLedger, policy domain.AdRewardPolicy, now time.Time) time.Time {
	_, reset := domain.AdDay(now)
	switch reason {
	case domain.AdDailyLimit:
		return reset
	case domain.AdBankFull:
		// Room for one more full reward opens when the earned end is one
		// reward closer than the bank; open tickets are bounded anyway.
		reward := time.Duration(policy.RewardMinutes) * time.Minute
		bank := time.Duration(policy.BankDays) * 24 * time.Hour
		return ledger.EarnedUntil.Add(time.Duration(ledger.OpenTickets+1) * reward).Add(-bank)
	default:
		return now.Add(time.Minute)
	}
}

// CreditAdTicket applies one verified callback to its ticket, at most once.
func (s *Store) CreditAdTicket(ctx context.Context, ticketID, digest string, policy domain.AdRewardPolicy, now time.Time) (string, error) {
	if !domain.ValidID(ticketID) || !digestOK(digest) || !policy.Valid() {
		return "", domain.ErrInvalid
	}
	ctx, cancel, tx, err := s.adTx(ctx)
	defer cancel()
	if err != nil {
		return "", err
	}
	defer rollback(tx)
	q := qsub.New(tx)
	owner, err := q.AdTicketOwner(ctx, uid(ticketID))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.AdOutcomeUnknownTicket, nil
	}
	if err != nil {
		return "", domain.ErrUnavailable
	}
	if _, err = q.LockOwner(ctx, owner); errors.Is(err, pgx.ErrNoRows) {
		return app.AdOutcomeAccountInactive, nil
	} else if err != nil {
		return "", domain.ErrUnavailable
	}
	ticket, err := q.LockAdTicket(ctx, uid(ticketID))
	if errors.Is(err, pgx.ErrNoRows) {
		// Pruned or erased after the owner was read.
		return app.AdOutcomeUnknownTicket, nil
	}
	if err != nil || ticket.AccountID != owner {
		return "", domain.ErrUnavailable
	}
	if ticket.State != domain.AdTicketOpen {
		if ticket.TransactionDigest.Valid && ticket.TransactionDigest.String == digest {
			return app.AdOutcomeDuplicate, nil
		}
		return app.AdOutcomeTicketUsed, nil
	}
	if _, err = q.AdTransactionTicket(ctx, digest); err == nil {
		return app.AdOutcomeDuplicate, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrUnavailable
	}
	account := idstr(owner)
	settle := qsub.SettleAdTicketParams{ID: uid(ticketID), State: domain.AdTicketRefused, TransactionDigest: digest, SettledAt: stamp(now)}
	outcome := app.AdOutcomeExpired
	if now.Before(ticket.ExpiresAt.Time) {
		ledger, err := adLedger(ctx, q, account, now)
		if err != nil {
			return "", domain.ErrUnavailable
		}
		until, minutes, reason := policy.Credit(ledger, now)
		outcome = string(reason)
		if reason == domain.AdOK {
			day, _ := domain.AdDay(now)
			settle.State, settle.CreditedDay, settle.CreditedMinutes = domain.AdTicketCredited, adDate(day), int32(minutes)
			if err = q.SaveAdBalance(ctx, qsub.SaveAdBalanceParams{AccountID: owner, ValidUntil: stamp(until), Now: stamp(now)}); err != nil {
				return "", domain.ErrUnavailable
			}
			outcome = app.AdOutcomeCredited
		}
	}
	if changed, err := q.SettleAdTicket(ctx, settle); err != nil || changed != 1 {
		return "", domain.ErrUnavailable
	}
	if err = tx.Commit(ctx); err != nil {
		return "", domain.ErrUnavailable
	}
	return outcome, nil
}
