package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// The api and the worker are two containers of one pod with one replica: the
// pod leaves the Service when the worker exits. So the worker leaves only on
// a signal, a configuration that cannot work or a schema it must not touch;
// it waits for a database that is away.

// schemaCheckTimeout bounds one start check against a silent server.
const schemaCheckTimeout = 10 * time.Second

// logStarted is the one line that says a worker is running and with which
// optional sender. The runbooks look for it.
func logStarted(ctx context.Context, logger *telemetry.Logger, pushConfigured bool) {
	logger.Info(ctx, "worker.started", "worker started", slog.Bool("push_configured", pushConfigured))
}

// standbyWait is how often a standby is asked whether it is the primary now.
// Tests shorten it.
var standbyWait = 10 * time.Second

var errStandby = errors.New("worker: the database is a standby")

// writable is the schema check of a worker. All its work writes, so a standby
// has none, and its schema counts only once it is promoted.
func writable(inspect func(context.Context) (migrate.Database, error)) func(context.Context) error {
	return func(ctx context.Context) error {
		server, err := inspect(ctx)
		if server.Recovering {
			return errStandby
		}
		return err
	}
}

// waitForSchema blocks until the database answers the schema check. An
// unreachable database is retried until the process is signaled, and a standby
// until it is promoted, with one line in the log; a schema verdict is final
// and refuses to run work.
func waitForSchema(ctx context.Context, logger *telemetry.Logger, check func(context.Context) error) error {
	var backoff jobs.OutageBackoff
	standby := false
	for {
		attempt, cancel := context.WithTimeout(ctx, schemaCheckTimeout)
		err := check(attempt)
		cancel()
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errStandby):
			if !standby {
				standby = true
				logger.Info(ctx, "worker.database-standby", "the database is a standby; work starts when it is promoted")
			}
			backoff.Reset()
			if !sleep(ctx, standbyWait) {
				return ctx.Err()
			}
			continue
		case !errors.Is(err, migrate.ErrUnreachable):
			return errors.New("worker: database schema is not compatible")
		}
		wait := backoff.Next()
		logger.Warn(ctx, "worker.database-unreachable", "waiting for the database before starting work",
			slog.String("retry_in", wait.String()))
		if !sleep(ctx, wait) {
			return ctx.Err()
		}
	}
}

// runSchedules enqueues due schedules every interval until the dispatchers
// stop. maintain runs first in every round and handles its own errors. A tick
// that fails is retried with a growing wait inside the same round: schedule
// keys are per period, so a repeated tick never duplicates work.
func runSchedules(ctx context.Context, logger *telemetry.Logger, interval time.Duration, maintain func(context.Context), tick func(context.Context) error, stopped <-chan error) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		maintain(ctx)
		var backoff jobs.OutageBackoff
		for err := tick(ctx); err != nil && ctx.Err() == nil; err = tick(ctx) {
			wait := backoff.Next()
			logger.Warn(ctx, "jobs.schedule-unavailable", "schedules could not be enqueued; the worker keeps running and retries",
				slog.String("retry_in", wait.String()), slog.String("error", jobs.SafeError(err)))
			if !sleep(ctx, wait) {
				break
			}
		}
		select {
		case <-ctx.Done():
			return <-stopped
		case err := <-stopped:
			return err
		case <-ticker.C:
		}
	}
}

// sleep waits and reports whether the context is still live.
func sleep(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
