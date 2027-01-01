package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	cloudadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/adapters"
	cloudapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/application"
	ledgeradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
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

// eraseAccountPrivateData removes the synced ledger, the alerts and the cloud
// snapshots of a deleted account (B-BR-PR12a). A large account stays pending
// and continues in the next pass. A deletion requested before the rule keeps
// its ledger and alerts. snapshots is where their objects are: without it an
// account that has any stays pending.
func eraseAccountPrivateData(pool *pgxpool.Pool, snapshots cloudapp.SnapshotObjectStore) func(context.Context, accountapp.ErasureClaim) error {
	batches := func(erase func(context.Context, string, int) (bool, error)) accountapp.EraseScope {
		return accountapp.EraseInBatches(func(ctx context.Context, accountID string) (done bool, err error) {
			for batch := 0; batch < privateEraseBatches && !done && err == nil; batch++ {
				done, err = erase(ctx, accountID, privateEraseRows)
			}
			return done, err
		})
	}
	cloudStore := cloudadapters.NewStore(pool)
	cloudStore.Objects = snapshots
	ledger, alerts, cloud := batches(ledgeradapters.NewStore(pool).EraseAccountBatch), batches(alertsadapters.NewStore(pool).EraseAccountBatch), batches(cloudStore.EraseSnapshotsBatch)
	return func(ctx context.Context, claim accountapp.ErasureClaim) error {
		if claim.RequestedAt.Before(privateErasureRuleSince) {
			return cloud(ctx, claim.AccountID)
		}
		return accountapp.EraseScopes(ctx, claim.AccountID, ledger, alerts, cloud)
	}
}

// The reconciler erases the contributor inline and also records a durable
// recovery job. Only that fallback waits for the inline attempt's deadline.
// Work produced by the erasure (for example, recomputing prices) runs now.
func enqueueAccountErasureJob(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
	var notBefore time.Time
	if kind == "privacy-erasure" {
		notBefore, _ = ctx.Deadline()
	}
	_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, notBefore)
	return err
}
