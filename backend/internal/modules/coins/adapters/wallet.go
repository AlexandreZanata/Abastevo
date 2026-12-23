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

// Join records the terms and the installation of a signed account
// (B-BR-COIN-01, -02). Repeating it converges.
func (s *Store) Join(ctx context.Context, p app.Principal, digest, terms string, now time.Time) (app.Membership, error) {
	var view app.Membership
	err := s.owned(ctx, p, true, func(ctx context.Context, _ pgx.Tx, q *qcoins.Queries) error {
		account := uid(p.AccountID)
		if err := q.SaveJoin(ctx, qcoins.SaveJoinParams{AccountID: account, TermsVersion: terms, Now: stamp(now)}); err != nil {
			return err
		}
		// Two accounts of one phone race for the digest: the unique key makes
		// the second wait, and it then reads the first one as the owner.
		if err := q.ClaimInstallation(ctx, qcoins.ClaimInstallationParams{InstallationDigest: digest, AccountID: account, Now: stamp(now)}); err != nil {
			return err
		}
		owner, err := q.InstallationOwner(ctx, digest)
		if err != nil {
			return err
		}
		if owner != account {
			return domain.ErrDeviceInUse
		}
		view, err = readMembership(ctx, q, p.AccountID, now)
		return err
	})
	if err != nil {
		return app.Membership{}, err
	}
	return view, nil
}

// Leave ends the period of the account and turns its public title off.
func (s *Store) Leave(ctx context.Context, p app.Principal, now time.Time) (app.Membership, error) {
	var view app.Membership
	err := s.owned(ctx, p, true, func(ctx context.Context, _ pgx.Tx, q *qcoins.Queries) error {
		_, err := q.SaveLeave(ctx, qcoins.SaveLeaveParams{Now: stamp(now), AccountID: uid(p.AccountID)})
		if err != nil {
			return err
		}
		view, err = readMembership(ctx, q, p.AccountID, now)
		return err
	})
	if err != nil {
		return app.Membership{}, err
	}
	return view, nil
}

// SetGuardian changes the public title of a joined account.
func (s *Store) SetGuardian(ctx context.Context, p app.Principal, show bool, now time.Time) (app.Membership, error) {
	var view app.Membership
	err := s.owned(ctx, p, true, func(ctx context.Context, _ pgx.Tx, q *qcoins.Queries) error {
		changed, err := q.SaveGuardian(ctx, qcoins.SaveGuardianParams{ShowGuardian: show, Now: stamp(now), AccountID: uid(p.AccountID)})
		if err != nil {
			return err
		}
		if changed != 1 {
			return domain.ErrNotJoined
		}
		view, err = readMembership(ctx, q, p.AccountID, now)
		return err
	})
	if err != nil {
		return app.Membership{}, err
	}
	return view, nil
}

// exchangeFacts reads everything that decides an exchange.
func (s *Store) exchangeFacts(ctx context.Context, tx pgx.Tx, q *qcoins.Queries, accountID string, now time.Time) (domain.ExchangeFacts, qcoins.VisitTotalsRow, app.Membership, error) {
	var none app.Membership
	created, err := q.AccountCreatedAt(ctx, uid(accountID))
	if err != nil {
		return domain.ExchangeFacts{}, qcoins.VisitTotalsRow{}, none, err
	}
	row, found, err := member(ctx, q, accountID)
	if err != nil {
		return domain.ExchangeFacts{}, qcoins.VisitTotalsRow{}, none, err
	}
	totals, err := q.VisitTotals(ctx, uid(accountID))
	if err != nil {
		return domain.ExchangeFacts{}, qcoins.VisitTotalsRow{}, none, err
	}
	facts := domain.ExchangeFacts{
		AccountCreatedAt: created.Time.UTC(), CreditedVisits: int(totals.CreditedVisits), CreditedDays: int(totals.CreditedDays),
	}
	if found {
		blocked, err := q.AccountBlocked(ctx, uid(accountID))
		if err != nil {
			return domain.ExchangeFacts{}, qcoins.VisitTotalsRow{}, none, err
		}
		facts.Balance, facts.Suspended = int(row.Balance), blocked || suspension(row).InForce(now)
		none = membership(row, now)
	}
	if facts.OtherPremium, err = s.Premium.OtherPremiumActive(ctx, tx, accountID, now); err != nil {
		return domain.ExchangeFacts{}, qcoins.VisitTotalsRow{}, none, err
	}
	facts.CoinUntil, err = s.Premium.CoinValidUntil(ctx, tx, accountID)
	return facts, totals, none, err
}

// Wallet reads the whole state of the owner in one transaction.
func (s *Store) Wallet(ctx context.Context, p app.Principal, now time.Time, enabled bool) (app.Wallet, error) {
	var wallet app.Wallet
	err := s.owned(ctx, p, false, func(ctx context.Context, tx pgx.Tx, q *qcoins.Queries) error {
		facts, totals, view, err := s.exchangeFacts(ctx, tx, q, p.AccountID, now)
		if err != nil {
			return err
		}
		day, dayEnd := domain.CoinDay(now)
		week, weekEnd := domain.CoinWeek(now)
		usage, err := q.Usage(ctx, qcoins.UsageParams{CoinDay: date(day), CoinWeek: date(week), AccountID: uid(p.AccountID)})
		if err != nil {
			return err
		}
		visits, err := visitPage(ctx, q, p.AccountID, app.VisitCursor{}, walletVisits)
		if err != nil {
			return err
		}
		stations, err := q.OwnStations(ctx, qcoins.OwnStationsParams{AccountID: uid(p.AccountID), RowLimit: ownStations})
		if err != nil {
			return err
		}
		own := make([]string, 0, len(stations))
		for _, station := range stations {
			own = append(own, idText(station))
		}
		wallet = app.Wallet{
			Enabled: enabled, Policy: domain.PolicyVersion, Membership: view, Balance: facts.Balance,
			PendingCoins: int(totals.PendingCoins), PendingVisits: int(totals.PendingVisits),
			Limits: app.Limits{
				DayVisits: int(usage.DayVisits), DayLimit: domain.DailyVisits, DayResetsAt: dayEnd,
				WeekCoins: int(usage.WeekCoins), WeekLimit: domain.WeeklyCoins, WeekResetsAt: weekEnd,
				DayVisitsLeft: max(0, domain.DailyVisits-int(usage.DayVisits)),
				WeekCoinsLeft: max(0, domain.WeeklyCoins-int(usage.WeekCoins)),
			},
			FirstExchange: app.FirstExchange{
				Ready: facts.FirstExchangeReady(now), AccountReadyAt: facts.AccountCreatedAt.Add(domain.FirstExchangeAge),
				Visits: facts.CreditedVisits, VisitsNeeded: domain.FirstExchangeVisits,
				Days: facts.CreditedDays, DaysNeeded: domain.FirstExchangeDays,
			},
			Visits: visits, OwnStationIDs: own,
		}
		if facts.CoinUntil.After(now) {
			wallet.PremiumUntil = optional(facts.CoinUntil)
		}
		for _, offer := range domain.Offers() {
			reason := domain.ExchangeOff
			if enabled {
				reason = offer.Admit(facts, now)
			}
			wallet.Offers = append(wallet.Offers, app.OfferView{Offer: offer, Available: reason == domain.ExchangeOK, Reason: reason})
		}
		return nil
	})
	if err != nil {
		return app.Wallet{}, err
	}
	return wallet, nil
}

func visitPage(ctx context.Context, q *qcoins.Queries, accountID string, after app.VisitCursor, limit int) ([]app.VisitView, error) {
	params := qcoins.VisitPageParams{AccountID: uid(accountID), BeforeAt: stamp(after.At), RowLimit: int32(limit)}
	if after.ID != "" {
		params.BeforeID = uid(after.ID)
	}
	rows, err := q.VisitPage(ctx, params)
	if err != nil {
		return nil, err
	}
	visits := make([]app.VisitView, 0, len(rows))
	for _, r := range rows {
		visits = append(visits, visitView(r))
	}
	return visits, nil
}

func visitView(r qcoins.VisitPageRow) app.VisitView {
	view := app.VisitView{
		ID: idText(r.ID), StationID: idText(r.StationID), StationName: r.StationName, ReceivedAt: r.ReceivedAt.Time.UTC(),
		State: domain.State(r.State), Coins: int(r.Coins), Reason: domain.Reason(r.Reason.String),
		InReview: r.ReviewState == string(domain.ReviewWaiting), ClosedAt: instant(r.ClosedAt),
	}
	if view.State == domain.Pending {
		view.ReleaseAt = instant(r.ReleaseAt)
	}
	return view
}

// VisitPage reads visits of the owner, newest first.
func (s *Store) VisitPage(ctx context.Context, p app.Principal, after app.VisitCursor, limit int) ([]app.VisitView, error) {
	var visits []app.VisitView
	err := s.owned(ctx, p, false, func(ctx context.Context, _ pgx.Tx, q *qcoins.Queries) (err error) {
		visits, err = visitPage(ctx, q, p.AccountID, after, limit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return visits, nil
}

func ledgerEntries(rows []qcoins.LedgerPageRow) []app.LedgerEntry {
	entries := make([]app.LedgerEntry, 0, len(rows))
	for _, r := range rows {
		entries = append(entries, app.LedgerEntry{
			Sequence: r.Sequence, Kind: r.Kind, Coins: int(r.Coins), Balance: int(r.BalanceAfter), VisitID: idText(r.VisitID),
			Offer: r.Offer.String, PremiumUntil: instant(r.PremiumUntil), At: r.CreatedAt.Time.UTC(),
		})
	}
	return entries
}

// LedgerPage reads entries of the owner, newest first.
func (s *Store) LedgerPage(ctx context.Context, p app.Principal, before int64, limit int) ([]app.LedgerEntry, error) {
	var entries []app.LedgerEntry
	err := s.owned(ctx, p, false, func(ctx context.Context, _ pgx.Tx, q *qcoins.Queries) error {
		rows, err := q.LedgerPage(ctx, qcoins.LedgerPageParams{AccountID: uid(p.AccountID), Before: before, RowLimit: int32(limit)})
		if err != nil {
			return err
		}
		entries = ledgerEntries(rows)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// Redeem exchanges coins for Premium time. Ledger entry and time commit
// together, and the same operation ID returns the first result.
func (s *Store) Redeem(ctx context.Context, p app.Principal, operationID string, offer domain.Offer, now time.Time) (app.Redemption, error) {
	result := app.Redemption{OperationID: operationID, Offer: offer}
	err := s.owned(ctx, p, true, func(ctx context.Context, tx pgx.Tx, q *qcoins.Queries) error {
		first, err := q.LedgerOperation(ctx, qcoins.LedgerOperationParams{AccountID: uid(p.AccountID), OperationID: uid(operationID)})
		if err == nil {
			if first.Offer.String != offer.ID {
				return domain.ErrConflict
			}
			result.Offer.Coins, result.Balance, result.Replayed = -int(first.Coins), int(first.BalanceAfter), true
			result.PremiumUntil, result.At = first.PremiumUntil.Time.UTC(), first.CreatedAt.Time.UTC()
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		facts, _, _, err := s.exchangeFacts(ctx, tx, q, p.AccountID, now)
		if err != nil {
			return err
		}
		if reason := offer.Admit(facts, now); reason != domain.ExchangeOK {
			return &app.ExchangeRefusal{Reason: reason}
		}
		until, err := s.Premium.ExtendCoinTime(ctx, tx, p.AccountID, offer.Time(), domain.PremiumBank, now)
		if err != nil {
			return err
		}
		result.PremiumUntil, result.At = until, now.UTC().Truncate(time.Microsecond)
		result.Balance, err = addEntry(ctx, q, p.AccountID, qcoins.InsertLedgerEntryParams{
			Kind: app.KindRedeem, Coins: int32(-offer.Coins), OperationID: uid(operationID),
			Offer: pgtype.Text{String: offer.ID, Valid: true}, PremiumUntil: stamp(until),
		}, now)
		return err
	})
	if err != nil {
		return app.Redemption{}, err
	}
	return result, nil
}
