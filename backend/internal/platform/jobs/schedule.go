package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
)

// Schedule is one recurring enqueue rule. Period buckets the cadence
// (including minutes); the dedupe key joins schedule, period and payload hash,
// so restarts and overlapping ticks converge on a single row instead of
// duplicating work. Disabled schedules never enqueue; re-enabling resumes
// from the current period without backfill.
type Schedule struct {
	Name     string
	Kind     string
	Version  int
	Interval time.Duration
	// NotBefore is the time of the day, in UTC, before which a daily period does not
	// start. Zero starts it at midnight.
	NotBefore time.Duration
	Enabled   bool
	Reason    string
	Build     func(period string) map[string]any
	// Coalesce skips a period while a job of this kind still waits or runs.
	// Use it for long repeated work that reads the current state. A killed
	// worker holds its lease for minutes, so the sweeps that must run every
	// minute stay without it. Enqueue itself never coalesces.
	Coalesce bool
}

const (
	// finishedScheduleRetention outlives the longest schedule interval, so a
	// purged key can never be enqueued again.
	finishedScheduleRetention = 7 * 24 * time.Hour
	finishedScheduleBatch     = 2000
)

// PurgeFinished removes one bounded batch of finished scheduled runs. Queued,
// failed and dead runs stay, and so does every business job.
func (s *Scheduler) PurgeFinished(ctx context.Context) (int64, error) {
	return platform.New(s.pool).PurgeFinishedSchedules(ctx, platform.PurgeFinishedSchedulesParams{
		FinishedBefore: pgtype.Timestamptz{Time: s.now().Add(-finishedScheduleRetention), Valid: true},
		Batch:          finishedScheduleBatch,
	})
}

// scheduleKeyPrefix starts the dedupe key of every scheduled run. The purge
// of finished runs matches it too.
const scheduleKeyPrefix = "schedule:"

// Scheduler ticks schedules into the queue.
type Scheduler struct {
	pool      *pgxpool.Pool
	schedules []Schedule
	now       func() time.Time
}

// NewScheduler wires schedules to a pool.
func NewScheduler(pool *pgxpool.Pool, schedules []Schedule) *Scheduler {
	return &Scheduler{pool: pool, schedules: schedules, now: time.Now}
}

// Validate refuses a schedule set that can never run correctly. The worker
// calls it once at start, so that a later Tick can fail only because the
// database is away.
func (s *Scheduler) Validate() error {
	for _, sch := range s.schedules {
		if sch.Enabled && sch.Interval >= finishedScheduleRetention {
			return fmt.Errorf("jobs: schedule %s outlives the retention of finished runs", sch.Name)
		}
	}
	return nil
}

// Period formats the bucket for an interval at a time.
func Period(interval time.Duration, at time.Time) string {
	if interval <= 0 {
		return ""
	}
	at = at.UTC()
	switch interval {
	case 24 * time.Hour:
		y, m, d := at.Date()
		return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
	case time.Hour:
		y, m, d := at.Date()
		return fmt.Sprintf("%04d-%02d-%02dT%02d", y, m, d, at.Hour())
	default:
		return at.Truncate(interval).Format(time.RFC3339Nano)
	}
}

// Tick processes every due enabled schedule, returning schedules handled.
// Dedupe convergence (not locking) makes concurrent ticks and restarts
// safe: at most one row exists per schedule and period.
func (s *Scheduler) Tick(ctx context.Context) (int, error) {
	now := s.now()
	handled := 0
	for _, sch := range s.schedules {
		if !sch.Enabled {
			continue
		}
		if sch.Interval >= finishedScheduleRetention {
			return handled, fmt.Errorf("jobs: schedule %s outlives the retention of finished runs", sch.Name)
		}
		if sch.Interval <= 0 || sch.Build == nil {
			continue
		}
		if now.UTC().Sub(now.UTC().Truncate(24*time.Hour)) < sch.NotBefore {
			continue
		}
		if sch.Coalesce {
			live, err := platform.New(s.pool).HasLiveJob(ctx, sch.Kind)
			if err != nil {
				return handled, err
			}
			if live {
				handled++
				continue
			}
		}
		period := Period(sch.Interval, now)
		body := sch.Build(period)
		body["version"] = sch.Version
		raw, err := json.Marshal(body)
		if err != nil {
			return handled, err
		}
		dedupe := scheduleKeyPrefix + sch.Name + ":" + period
		if _, err := Enqueue(ctx, s.pool, sch.Kind, raw, dedupe, 3, time.Time{}); err != nil {
			return handled, err
		}
		handled++
	}
	return handled, nil
}
