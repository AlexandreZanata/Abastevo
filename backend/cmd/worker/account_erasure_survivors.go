package main

import (
	"context"
	"log/slog"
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
// open. It reads and never erases: that decision is the owner's.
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
	scanned, held, ledger, alerts, complete, err := countErasedAccountData(ctx, s.pool)
	if err != nil {
		return err
	}
	age := 0
	if open > 0 {
		age = int(time.Since(oldest).Hours())
	}
	s.logger.Info(ctx, "account-erasure.survivors", "deleted accounts that still hold ledger or alert content, nothing erased",
		slog.Int("scanned", scanned), slog.Int("accounts_with_data", held),
		slog.Int("with_ledger", ledger), slog.Int("with_alerts", alerts), slog.Bool("complete", complete),
		slog.Int("open_requests", open), slog.Int("open_before_rule", beforeRule), slog.Int("oldest_open_hours", age))
	return nil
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
