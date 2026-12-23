//go:build integration

package migrate_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/standbytest"
)

// The state of a server on real replication: unknown age before the first
// transaction, an age that grows while the replay stands still, the missing
// migration of a standby that is behind, and a plain primary after promotion.
func TestInspectFollowsARealStandby(t *testing.T) {
	ctx := t.Context()
	pair := standbytest.Start(t)
	connect := func(dsn string) *pgxpool.Pool {
		t.Helper()
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		return pool
	}
	primary, standby := connect(pair.Primary), connect(pair.Standby)
	read := func(pool *pgxpool.Pool) migrate.Database {
		t.Helper()
		server, err := migrate.ReadDatabase(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		return server
	}
	if server := read(primary); server != (migrate.Database{}) {
		t.Fatalf("primary = %+v", server)
	}
	var none bool
	if err := standby.QueryRow(ctx, "SELECT pg_last_xact_replay_timestamp() IS NULL").Scan(&none); err != nil {
		t.Fatal(err)
	}
	if server := read(standby); !server.Recovering || server.Replayed == none {
		t.Fatalf("new standby = %+v, timestamp absent: %t", server, none)
	}

	if _, err := migrate.Apply(ctx, pair.Primary, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	pair.CatchUp(t)
	checker, err := migrate.NewChecker(dbmigrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if server, err := checker.Inspect(ctx, standby); err != nil || !server.Recovering || !server.Replayed || server.ReplayAge > time.Minute {
		t.Fatalf("current standby = %+v %v", server, err)
	}
	pair.Pause(t)
	before := read(standby).ReplayAge
	time.Sleep(1500 * time.Millisecond)
	if after := read(standby).ReplayAge; after < before+time.Second {
		t.Fatalf("age went from %v to %v while the replay stood still", before, after)
	}
	pair.Resume(t)

	if _, err := primary.Exec(ctx, "DELETE FROM schema_migrations WHERE version=(SELECT max(version) FROM schema_migrations)"); err != nil {
		t.Fatal(err)
	}
	pair.CatchUp(t)
	if _, err := checker.Inspect(ctx, primary); err != nil {
		t.Fatalf("a primary one release behind is refused: %v", err)
	}
	if server, err := checker.Inspect(ctx, standby); err == nil || !server.Recovering {
		t.Fatalf("a standby that misses a migration passes: %+v %v", server, err)
	}
	pair.Promote(t)
	if server, err := checker.Inspect(ctx, standby); err != nil || server != (migrate.Database{}) {
		t.Fatalf("promoted standby = %+v %v", server, err)
	}
}
