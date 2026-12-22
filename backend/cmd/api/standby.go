package main

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/health"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
)

// maxReplayAge is how old the data of a standby may be before its process
// leaves the readers to the other server. The jobs of the worker commit every
// few seconds, so an older transaction means a broken replication and not a
// quiet night; a restart of the primary stays inside it. Tests shorten it.
var maxReplayAge = 10 * time.Minute

// databaseChecks are the readiness checks of the database. The schema check
// reads the state of the server in the same round trip and the replication
// check judges it, so a standby costs no query more than a primary and the log
// names what is wrong. A primary has no replication to judge.
func databaseChecks(ping func(context.Context) error, inspect func(context.Context) (migrate.Database, error)) []health.Check {
	// One round runs at a time and in order: no lock is needed.
	var server migrate.Database
	return []health.Check{
		{Name: "db", Fn: ping},
		{Name: "schema", Fn: func(ctx context.Context) (err error) {
			server, err = inspect(ctx)
			return err
		}},
		{Name: "replication", Fn: func(context.Context) error {
			switch {
			case !server.Recovering:
				return nil
			case !server.Replayed:
				return errors.New("standby has applied no transaction since it started")
			case server.ReplayAge > maxReplayAge:
				return errors.New("standby is too old")
			}
			return nil
		}},
	}
}

// replicationMetrics are the values of database_in_recovery and
// replica_replay_age_seconds: NaN when they are not known, and age zero on a
// primary, which has nothing to replay.
func replicationMetrics(server migrate.Database, err error) (recovery, age float64) {
	switch {
	case err != nil:
		return math.NaN(), math.NaN()
	case !server.Recovering:
		return 0, 0
	case !server.Replayed:
		return 1, math.NaN()
	}
	return 1, server.ReplayAge.Seconds()
}
