package jobs

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// The ways one run of a job ends, as the worker log names them.
const (
	resultDone      = "done"
	resultRetry     = "retry"     // Failed; it runs again after retry_in.
	resultDead      = "dead"      // Failed on its last attempt.
	resultPostponed = "postponed" // Not a failure; the attempt was given back.
	resultUnstored  = "unstored"  // The database was away; the effect may repeat.
)

type outcome struct {
	result  string
	retryIn time.Duration
	cause   string
}

// slowJob makes a scheduled success worth a line.
const slowJob = 30 * time.Second

// worthALine keeps the log readable: five schedules run every minute, and
// their quick success says nothing.
func worthALine(job Job, result string, took time.Duration) bool {
	return result != resultDone || took >= slowJob || !strings.HasPrefix(job.DedupeKey, scheduleKeyPrefix)
}

// report writes one line per job end. It never holds the payload, and the
// error text passes the same filter as every other log line.
func (d *Dispatcher) report(ctx context.Context, job Job, end outcome, took time.Duration) {
	if d.Log == nil || !worthALine(job, end.result, took) {
		return
	}
	fields := []any{
		slog.String("job_type", job.Kind), slog.String("job_id", job.ID),
		slog.Int("attempt", int(job.Attempts)), slog.Int("max_attempts", int(job.MaxAttempts)),
		slog.String("result", end.result), slog.Int64("duration_ms", took.Milliseconds()),
	}
	if end.retryIn > 0 {
		fields = append(fields, slog.String("retry_in", end.retryIn.String()))
	}
	if end.cause != "" {
		fields = append(fields, slog.String("error", safeText(end.cause)))
	}
	if end.result == resultDone || end.result == resultPostponed {
		d.Log.Info(ctx, "jobs.finished", "job finished", fields...)
		return
	}
	d.Log.Warn(ctx, "jobs.finished", "job finished", fields...)
}
