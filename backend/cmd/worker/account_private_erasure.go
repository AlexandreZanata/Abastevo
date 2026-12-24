package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accountapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	ledgeradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

const (
	// One transaction removes at most privateEraseRows rows of each kind, and
	// one pass of an account runs at most privateEraseBatches of them.
	privateEraseRows    = 1000
	privateEraseBatches = 20
	// The daily count reads at most this many pages of deleted accounts.
	erasedAccountsPage  = 500
	erasedAccountsPages = 200
)

// eraseAccountPrivateData removes the synced ledger and the alerts of a deleted
// account (B-BR-PR12a). A large account stays pending and continues in the
// next pass.
func eraseAccountPrivateData(ctx context.Context, pool *pgxpool.Pool, accountID string) error {
	for _, erase := range []func(context.Context, string, int) (bool, error){
		ledgeradapters.NewStore(pool).EraseAccountBatch,
		alertsadapters.NewStore(pool).EraseAccountBatch,
	} {
		done := false
		for batch := 0; batch < privateEraseBatches && !done; batch++ {
			var err error
			if done, err = erase(ctx, accountID, privateEraseRows); err != nil {
				return err
			}
		}
		if !done {
			return accountapp.ErrErasurePending
		}
	}
	return nil
}

// erasedAccountDataCount reports, in numbers only, how many accounts deleted
// before still hold ledger or alert content. It reads and never erases: that
// decision is the owner's.
func erasedAccountDataCount(pool *pgxpool.Pool, logger *telemetry.Logger) privacyapp.NamedPurge {
	return privacyapp.NamedPurge{Name: "erased-accounts-holding-data", Purge: func(ctx context.Context) (privacyapp.CategoryReport, error) {
		scanned, held, ledger, alerts, complete, err := countErasedAccountData(ctx, pool)
		if err != nil {
			// A failed count must not repeat the whole retention run.
			logger.Warn(ctx, "account-erasure.survivors-unavailable", "the count runs again tomorrow")
			return privacyapp.CategoryReport{}, nil
		}
		logger.Info(ctx, "account-erasure.survivors", "deleted accounts that still hold ledger or alert content, nothing erased",
			slog.Int("scanned", scanned), slog.Int("accounts_with_data", held),
			slog.Int("with_ledger", ledger), slog.Int("with_alerts", alerts), slog.Bool("complete", complete))
		return privacyapp.CategoryReport{}, nil
	}}
}

func countErasedAccountData(ctx context.Context, pool *pgxpool.Pool) (scanned, held, ledger, alerts int, complete bool, err error) {
	accounts := accountadapters.NewPGStore(pool)
	ledgerStore, alertStore := ledgeradapters.NewStore(pool), alertsadapters.NewStore(pool)
	after := ""
	for range erasedAccountsPages {
		page, err := accounts.ErasedAccounts(ctx, after, erasedAccountsPage)
		if err != nil {
			return 0, 0, 0, 0, false, err
		}
		if len(page) == 0 {
			return scanned, held, ledger, alerts, true, nil
		}
		withLedger, err := ledgerStore.ContentAccounts(ctx, page)
		if err != nil {
			return 0, 0, 0, 0, false, err
		}
		withAlerts, err := alertStore.ContentAccounts(ctx, page)
		if err != nil {
			return 0, 0, 0, 0, false, err
		}
		either := map[string]bool{}
		for _, id := range append(withLedger, withAlerts...) {
			either[id] = true
		}
		scanned, held = scanned+len(page), held+len(either)
		ledger, alerts = ledger+len(withLedger), alerts+len(withAlerts)
		after = page[len(page)-1]
	}
	return scanned, held, ledger, alerts, false, nil
}
