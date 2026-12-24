package main

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	ledgeradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

const erasedAccountSurvivorsKind = "account-erasure-survivors"

// erasedAccountSurvivorsSchedule has its own name, so the first tick of a
// release counts even when that day's retention run already happened.
func erasedAccountSurvivorsSchedule() jobs.Schedule {
	return jobs.Schedule{
		Name: "account-erasure-survivors-daily", Kind: erasedAccountSurvivorsKind, Version: 1,
		Interval: 24 * time.Hour, Enabled: true,
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
}

// erasedAccountSurvivors reports, in numbers only, how many accounts deleted
// before still hold ledger or alert content and which deletions are still
// open. It reads and never erases: that decision is the owner's. A deletion
// requested since the rule that a previous release completed, before this one
// or during a rollback, is counted apart (completed_since_rule).
type erasedAccountSurvivors struct {
	pool   *pgxpool.Pool
	logger *telemetry.Logger
}

func (erasedAccountSurvivors) Kind() string { return erasedAccountSurvivorsKind }
func (erasedAccountSurvivors) Version() int { return 1 }

func (s erasedAccountSurvivors) Handle(ctx context.Context, _ jobs.Job) error {
	open, beforeRule, oldest, err := accountadapters.NewPGStore(s.pool).OpenErasureRequests(ctx, privateErasureRuleSince)
	if err != nil {
		return err
	}
	found, err := countErasedAccountData(ctx, s.pool)
	if err != nil {
		return err
	}
	age := 0
	if open > 0 {
		age = int(time.Since(oldest).Hours())
	}
	s.logger.Info(ctx, "account-erasure.survivors", "deleted accounts that still hold ledger or alert content, nothing erased",
		slog.Int("scanned", found.scanned), slog.Int("accounts_with_data", found.held),
		slog.Int("with_ledger", found.ledger), slog.Int("with_alerts", found.alerts), slog.Bool("complete", found.complete),
		slog.Int("completed_since_rule", found.sinceRule),
		slog.Int("open_requests", open), slog.Int("open_before_rule", beforeRule), slog.Int("oldest_open_hours", age))
	return nil
}

type erasedAccountData struct {
	scanned, held, ledger, alerts, sinceRule int
	// complete is false when the page limit ended the count early.
	complete bool
}

func countErasedAccountData(ctx context.Context, pool *pgxpool.Pool) (erasedAccountData, error) {
	accounts := accountadapters.NewPGStore(pool)
	ledgerStore, alertStore := ledgeradapters.NewStore(pool), alertsadapters.NewStore(pool)
	var found erasedAccountData
	after := ""
	for range erasedAccountsPages {
		page, err := accounts.ErasedAccounts(ctx, after, erasedAccountsPage)
		if err != nil {
			return found, err
		}
		if len(page) == 0 {
			found.complete = true
			return found, nil
		}
		withLedger, err := ledgerStore.ContentAccounts(ctx, page)
		if err != nil {
			return found, err
		}
		withAlerts, err := alertStore.ContentAccounts(ctx, page)
		if err != nil {
			return found, err
		}
		either := map[string]bool{}
		for _, id := range append(withLedger, withAlerts...) {
			either[id] = true
		}
		sinceRule, err := accounts.CompletedErasuresSince(ctx, slices.Collect(maps.Keys(either)), privateErasureRuleSince)
		if err != nil {
			return found, err
		}
		found.scanned, found.held, found.sinceRule = found.scanned+len(page), found.held+len(either), found.sinceRule+sinceRule
		found.ledger, found.alerts = found.ledger+len(withLedger), found.alerts+len(withAlerts)
		after = page[len(page)-1]
	}
	return found, nil
}
