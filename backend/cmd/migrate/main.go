// Command migrate is the restricted one-shot schema-migration tool.
//
// It applies the embedded append-only chain with lock/checksum ledger and
// exits non-zero on any failure. It then leaves the API login, which must never
// run DDL, with the runtime grants of its release (B-BR-EMP-671).
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	dbroles "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "anpfuel migrate:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	applied, early, err := migrate.ApplyRelease(ctx, cfg.DatabaseURL, dbmigrations.Files, dbroles.RuntimeGrants, migrate.RuntimeRole)
	if err != nil {
		return err
	}
	grants, err := migrate.GrantRuntime(ctx, cfg.DatabaseURL, dbroles.RuntimeGrants, dbroles.ServedGrants, migrate.RuntimeRole)
	if err != nil {
		return err
	}
	if grants.Applied {
		fmt.Fprintf(os.Stdout, "anpfuel migrate: runtime grants: %d added, %d removed\n", early+grants.Added, grants.Removed)
	}
	// The schema and the grants are in place: slow searches are no reason to
	// refuse the release.
	analyzed, err := migrate.RefreshStatistics(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "anpfuel migrate: some searches may be slow until ANALYZE runs:", err)
	}
	if len(analyzed) > 0 {
		fmt.Fprintf(os.Stdout, "anpfuel migrate: statistics refreshed for %v\n", analyzed)
	}
	if len(applied) == 0 {
		fmt.Fprintln(os.Stdout, "anpfuel migrate: schema already current")
		return nil
	}
	fmt.Fprintf(os.Stdout, "anpfuel migrate: applied %v\n", applied)
	return nil
}
