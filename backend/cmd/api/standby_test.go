package main

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/health"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
)

// firstFailure runs the checks in order, as a readiness round does.
func firstFailure(checks []health.Check) string {
	for _, check := range checks {
		if check.Fn(context.Background()) != nil {
			return check.Name
		}
	}
	return ""
}

func TestReadinessFollowsTheReplicationOfAStandby(t *testing.T) {
	var server migrate.Database
	var down, incompatible error
	checks := databaseChecks(func(context.Context) error { return down }, func(context.Context) (migrate.Database, error) { return server, incompatible })
	fresh := migrate.Database{Recovering: true, Replayed: true, ReplayAge: maxReplayAge}
	for _, c := range []struct {
		name               string
		server             migrate.Database
		down, incompatible error
		failed             string
	}{
		{name: "primary", server: migrate.Database{}},
		{name: "standby inside the limit", server: fresh},
		{name: "standby past the limit", server: migrate.Database{Recovering: true, Replayed: true, ReplayAge: maxReplayAge + time.Second}, failed: "replication"},
		// Nothing tells how old its data are, so it waits for one transaction.
		{name: "standby that applied nothing yet", server: migrate.Database{Recovering: true}, failed: "replication"},
		{name: "recovered", server: fresh},
		{name: "schema refused", server: fresh, incompatible: errors.New("behind"), failed: "schema"},
		{name: "database away", server: fresh, down: errors.New("refused"), failed: "db"},
		{name: "promoted", server: migrate.Database{}},
	} {
		server, down, incompatible = c.server, c.down, c.incompatible
		if failed := firstFailure(checks); failed != c.failed {
			t.Errorf("%s: failed check %q, want %q", c.name, failed, c.failed)
		}
	}
}

func TestReplicationMetricsSayUnknownAndNeverGuess(t *testing.T) {
	away := errors.New("refused")
	for _, c := range []struct {
		name          string
		server        migrate.Database
		err           error
		recovery, age float64
	}{
		{"primary", migrate.Database{}, nil, 0, 0},
		{"standby", migrate.Database{Recovering: true, Replayed: true, ReplayAge: 1500 * time.Millisecond}, nil, 1, 1.5},
		{"standby that applied nothing yet", migrate.Database{Recovering: true}, nil, 1, math.NaN()},
		{"database away", migrate.Database{}, away, math.NaN(), math.NaN()},
	} {
		recovery, age := replicationMetrics(c.server, c.err)
		if !sameValue(recovery, c.recovery) || !sameValue(age, c.age) {
			t.Errorf("%s: recovery %v age %v, want %v %v", c.name, recovery, age, c.recovery, c.age)
		}
	}
}

func sameValue(a, b float64) bool { return a == b || math.IsNaN(a) && math.IsNaN(b) }
