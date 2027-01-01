//go:build integration

package read

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestVersionUsesBoundedReadsAndCommittedChanges(t *testing.T) {
	ctx := t.Context()
	pool := freshPool(t)
	seedDirectory(t, pool)
	tracer := &searchTracer{name: "NearbyIndexVersion"}
	config := pool.Config()
	config.ConnConfig.Tracer = tracer
	traced, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	version := func() string {
		t.Helper()
		v, err := directory.New(traced).NearbyIndexVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var raw []byte
		if err := pool.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+tracer.sql, tracer.args...).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var plans []struct {
			Plan struct {
				Hit  int `json:"Shared Hit Blocks"`
				Read int `json:"Shared Read Blocks"`
			}
			Millis float64 `json:"Execution Time"`
		}
		if err := json.Unmarshal(raw, &plans); err != nil {
			t.Fatal(err)
		}
		n := plans[0].Plan.Hit + plans[0].Plan.Read
		t.Logf("version check blocks=%d time=%.3f ms", n, plans[0].Millis)
		if n > 16 {
			t.Error("version check still scans station sources")
		}
		return v
	}
	before := version()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "UPDATE directory_stations SET display_name='rolled back'"); err != nil {
		t.Fatal(err)
	}
	if version() != before {
		t.Error("published before commit")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if version() != before {
		t.Error("published after rollback")
	}
	if _, err := pool.Exec(ctx, "UPDATE directory_stations SET display_name='imported'"); err != nil {
		t.Fatal(err)
	}
	if version() == before {
		t.Error("committed update missed")
	}
}

func TestVersionReconcilesEvenAfterUntrackedSourceRestore(t *testing.T) {
	pool := freshPool(t)
	seedDirectory(t, pool)
	x := readyIndex(t, pool)
	snapshot := x.snapshot.Load()
	if _, err := pool.Exec(t.Context(), "ALTER TABLE directory_stations DISABLE TRIGGER USER; UPDATE directory_stations SET display_name='restored'; ALTER TABLE directory_stations ENABLE TRIGGER USER"); err != nil {
		t.Fatal(err)
	}
	x.now = func() time.Time { return snapshot.verified.Add(11 * time.Minute) }
	if err := x.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if x.snapshot.Load().stations == snapshot.stations {
		t.Fatal("stale copy reused after restore")
	}
}
