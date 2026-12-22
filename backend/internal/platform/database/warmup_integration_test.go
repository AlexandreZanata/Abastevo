//go:build integration

package database

import (
	"context"
	"testing"
	"time"
)

// geographyIsLoaded asks the server which libraries this session holds; the
// question itself loads none of them.
const geographyIsLoaded = `SELECT EXISTS (SELECT FROM pg_get_loaded_modules() WHERE file_name LIKE 'postgis-3%')`

// The first distance of a session loads PostGIS and its projection data. That
// belongs to opening the connection, not to the reader who gets it first.
func TestNewConnectionsAlreadyKnowDistances(t *testing.T) {
	pool, err := Open(t.Context(), testDSN(), RequestOptions().WithGeography())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for range 3 {
		conn, err := pool.Underlying().Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		var loaded bool
		if err := conn.QueryRow(t.Context(), geographyIsLoaded).Scan(&loaded); err != nil {
			t.Fatal(err)
		}
		if !loaded {
			t.Fatal("the reader of a new connection has to load PostGIS")
		}
	}
}

func TestSessionsWithGeographyAreReadyBeforeTheFirstReader(t *testing.T) {
	pool, err := Open(t.Context(), testDSN(), RequestOptions().WithGeography())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for deadline := time.Now().Add(10 * time.Second); pool.Underlying().Stat().IdleConns() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d idle connections", pool.Underlying().Stat().IdleConns())
		}
	}
}

// A database without PostGIS, or one that is too busy, still gets a working
// pool with its own session limits.
func TestAFailedWarmUpLeavesAWorkingSession(t *testing.T) {
	for name, statement := range map[string]string{
		"missing function": "SELECT no_such_function()",
		"too slow":         "SELECT pg_sleep(60)",
	} {
		t.Run(name, func(t *testing.T) {
			opts := RequestOptions()
			opts.WarmUp = statement
			pool, err := Open(t.Context(), testDSN(), opts)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var limit string
			if err := pool.Underlying().QueryRow(ctx, `SHOW statement_timeout`).Scan(&limit); err != nil {
				t.Fatal(err)
			}
			if limit != "15s" {
				t.Fatalf("the warm-up changed the session limit to %s", limit)
			}
		})
	}
}
