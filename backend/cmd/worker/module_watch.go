package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// moduleWatch looks at the contracts of the modules (B-BR-MODULE-01 to 10).
func moduleWatch(pool *pgxpool.Pool, logger *telemetry.Logger, disabledJobs ...string) func(context.Context) {
	looker := modulehealth.Looker{
		Pool: pool, Contracts: modulehealth.Contracts(), Revision: os.Getenv("ANPFUEL_REVISION"), Now: time.Now,
		DisabledJobs: disabledJobs,
		Changed: func(ctx context.Context, found modulehealth.Finding, event modulehealth.Event) {
			tell := logger.Warn
			if event == modulehealth.Closed {
				tell = logger.Info
			}
			tell(ctx, "modules.incident", "the state of a module changed", slog.String("event", string(event)), slog.String("module", found.Module),
				slog.String("signal", found.Signal), slog.String("level", string(found.Level)), slog.String("detail", found.Detail))
		},
	}
	return func(ctx context.Context) {
		looker.Run(ctx, func(ctx context.Context, err error) {
			logger.Warn(ctx, "modules.watch-unavailable", "nobody looks at the modules now; the next minute tries again", slog.String("error", jobs.SafeError(err)))
		})
	}
}
