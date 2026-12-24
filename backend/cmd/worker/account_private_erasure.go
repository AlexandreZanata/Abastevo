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
	ledger, alerts := ledgeradapters.NewStore(pool), alertsadapters.NewStore(pool)
	return func(ctx context.Context, claim accountapp.ErasureClaim) error {
		if claim.RequestedAt.Before(privateErasureRuleSince) {
			return nil
		}
		for _, erase := range []func(context.Context, string, int) (bool, error){
			ledger.EraseAccountBatch,
			alerts.EraseAccountBatch,
		} {
			done := false
			for batch := 0; batch < privateEraseBatches && !done; batch++ {
				var err error
				if done, err = erase(ctx, claim.AccountID, privateEraseRows); err != nil {
					return err
				}
			}
			if !done {
				return accountapp.ErrErasurePending
			}
		}
		return nil
	}
}
