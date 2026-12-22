package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

func testLogger(t *testing.T) (*telemetry.Logger, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	logger, err := telemetry.New(&out, "info", telemetry.RoleWorker)
	if err != nil {
		t.Fatal(err)
	}
	return logger, &out
}

func TestStartWaitsForTheDatabaseButNotForAnOldSchema(t *testing.T) {
	logger, out := testLogger(t)
	checks := 0
	err := waitForSchema(context.Background(), logger, func(context.Context) error {
		if checks++; checks == 1 {
			return migrate.ErrUnreachable
		}
		return nil
	})
	if err != nil || checks != 2 || !strings.Contains(out.String(), "worker.database-unreachable") {
		t.Fatalf("start = %v after %d checks, log %q", err, checks, out.String())
	}

	checks = 0
	err = waitForSchema(context.Background(), logger, func(context.Context) error {
		checks++
		return errors.New("migrate: schema is behind this build")
	})
	if err == nil || checks != 1 {
		t.Fatalf("old schema: err=%v after %d checks, want one refusal", err, checks)
	}

	ctx, cancel := context.WithCancel(context.Background())
	err = waitForSchema(ctx, logger, func(context.Context) error {
		cancel()
		return migrate.ErrUnreachable
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("signal while waiting = %v, want canceled", err)
	}
}

func TestScheduleRoundRetriesAFailedTick(t *testing.T) {
	logger, out := testLogger(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan error, 1)
	rounds, ticks := 0, 0
	err := runSchedules(ctx, logger, time.Hour, func(context.Context) { rounds++ }, func(context.Context) error {
		if ticks++; ticks == 1 {
			return errors.New("unexpected EOF")
		}
		stopped <- context.Canceled
		cancel()
		return nil
	}, stopped)
	if !errors.Is(err, context.Canceled) || ticks != 2 || rounds != 1 {
		t.Fatalf("err=%v ticks=%d rounds=%d, want the tick retried inside its round", err, ticks, rounds)
	}
	if !strings.Contains(out.String(), "jobs.schedule-unavailable") {
		t.Fatalf("the failure was not logged: %q", out.String())
	}
}

// push-delivery.md tells the operator to look for exactly this line.
func TestStartLineNamesThePushState(t *testing.T) {
	for _, configured := range []bool{true, false} {
		logger, out := testLogger(t)
		logStarted(context.Background(), logger, configured)
		var record map[string]any
		if err := json.Unmarshal(out.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if record["code"] != "worker.started" || record["push_configured"] != configured {
			t.Fatalf("start line = %v", record)
		}
	}
}

func TestStartWaitsQuietlyForAStandbyToBePromoted(t *testing.T) {
	logger, out := testLogger(t)
	wait := standbyWait
	standbyWait = time.Millisecond
	t.Cleanup(func() { standbyWait = wait })
	// A standby may still miss a migration that its primary has: no verdict
	// about its schema counts before it is promoted.
	server, verdict := migrate.Database{Recovering: true}, errors.New("migrate: standby has not received migration 000002")
	checks := 0
	err := waitForSchema(context.Background(), logger, writable(func(context.Context) (migrate.Database, error) {
		if checks++; checks == 50 {
			server, verdict = migrate.Database{}, nil
		}
		return server, verdict
	}))
	if err != nil || checks != 50 {
		t.Fatalf("start = %v after %d checks", err, checks)
	}
	if lines := strings.Count(out.String(), "\n"); lines != 1 || !strings.Contains(out.String(), "worker.database-standby") {
		t.Fatalf("%d log lines, want one: %s", lines, out.String())
	}

	server, verdict = migrate.Database{}, errors.New("migrate: incompatible schema")
	if err := waitForSchema(context.Background(), logger, writable(func(context.Context) (migrate.Database, error) { return server, verdict })); err == nil {
		t.Fatal("a primary with a refused schema started work")
	}
}
