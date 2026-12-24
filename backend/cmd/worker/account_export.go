package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
	privacyjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters/jobs"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// accountExportBuild builds the account data exports that the API queued
// (B-BR-EXP-04). It runs even with the switch off, so nothing stays queued.
func accountExportBuild(pool *pgxpool.Pool) privacyjobs.AccountExport {
	ports := privacyapp.AccountExportPorts{
		NewID:  jobs.NewUUIDv4,
		Store:  privacyadapters.AccountExportStore{Pool: pool},
		Source: privacyadapters.AccountSource{Pool: pool},
	}
	return privacyjobs.AccountExport{Build: func(ctx context.Context, id string) error {
		return privacyapp.BuildAccountExport(ctx, ports, id)
	}}
}

// accountExportPurge is the daily retention of account exports (EXP-05).
func accountExportPurge(pool *pgxpool.Pool) privacyapp.NamedPurge {
	store := privacyadapters.AccountExportStore{Pool: pool}
	return privacyapp.NamedPurge{Name: "account-exports", Purge: func(ctx context.Context) (privacyapp.CategoryReport, error) {
		purged, oldest, err := store.PurgeAccountExports(ctx, time.Now(), privacyapp.RetentionBatch)
		return privacyapp.CategoryReport{Purged: purged, OldestOverdue: oldest}, err
	}}
}
