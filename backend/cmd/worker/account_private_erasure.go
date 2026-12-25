package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	accountapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	ledgeradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters"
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

// privateErasureRuleSince is when B-BR-PR12a started. Erasing the ledger or
// the alerts of an account deleted earlier cannot be undone and is the owner's
// decision: the worker only counts them.
var privateErasureRuleSince = time.Date(2026, time.December, 24, 0, 0, 0, 0, time.UTC)

// eraseAccountPrivateData removes the synced ledger and the alerts of a deleted
// account (B-BR-PR12a). A large account stays pending and continues in the
// next pass. A deletion requested before the rule is left as it is.
func eraseAccountPrivateData(pool *pgxpool.Pool) func(context.Context, accountapp.ErasureClaim) error {
	batches := func(erase func(context.Context, string, int) (bool, error)) accountapp.EraseScope {
		return accountapp.EraseInBatches(func(ctx context.Context, accountID string) (done bool, err error) {
			for batch := 0; batch < privateEraseBatches && !done && err == nil; batch++ {
				done, err = erase(ctx, accountID, privateEraseRows)
			}
			return done, err
		})
	}
	ledger, alerts := batches(ledgeradapters.NewStore(pool).EraseAccountBatch), batches(alertsadapters.NewStore(pool).EraseAccountBatch)
	return func(ctx context.Context, claim accountapp.ErasureClaim) error {
		if claim.RequestedAt.Before(privateErasureRuleSince) {
			return nil
		}
		return accountapp.EraseScopes(ctx, claim.AccountID, ledger, alerts)
	}
}
