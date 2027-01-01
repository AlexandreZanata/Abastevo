//go:build integration

package adapters

import (
	"context"
	"errors"
	"io/fs"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5/pgconn"
)

// VAL-38. The synthetic restore changes only the incarnation marker here.
// scripts/tests/test-restore.sh checks how an actual dump changes that marker.
func TestLogicalRestoreWaitsForOneSuccessfulRetentionAcrossReplicas(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	f := orgtest.New(t)
	ctx := t.Context()
	first := &RetentionPGStore{Pool: f.RuntimePool(t, 4)}
	second := &RetentionPGStore{Pool: f.RuntimePool(t, 4)}
	refresh := func(query string) {
		t.Helper()
		if _, err := f.Admin.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	calls := atomic.Int32{}
	sweep := func(context.Context, time.Time) error { calls.Add(1); return nil }
	if err := first.afterRestore(ctx, sweep); err != nil || calls.Load() != 0 {
		t.Fatal("ordinary boot scanned the fleet", err, calls.Load())
	}
	// This is the state between the pre-data and post-data stages. Only the
	// restore owner can repopulate the view. The serving login must wait.
	refresh("REFRESH MATERIALIZED VIEW public.tracking_restore_generation WITH NO DATA")
	if err := first.afterRestore(ctx, sweep); err == nil || calls.Load() != 0 {
		t.Fatal("empty view let the API open", err)
	}
	for _, sql := range []string{"REFRESH MATERIALIZED VIEW public.tracking_restore_generation", "DELETE FROM public.tracking_restore_receipt", "INSERT INTO public.tracking_restore_receipt VALUES (true,gen_random_uuid())", "TRUNCATE public.tracking_restore_receipt"} {
		_, err := first.Pool.Exec(ctx, sql)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "42501" {
			t.Fatalf("runtime privilege for %s: %v", sql, err)
		}
	}
	refresh("REFRESH MATERIALIZED VIEW public.tracking_restore_generation")
	cause := errors.New("failed company")
	if err := first.afterRestore(ctx, func(context.Context, time.Time) error { return cause }); !errors.Is(err, cause) {
		t.Fatal("failure hidden", err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 2)
	go func() {
		done <- first.afterRestore(ctx, func(ctx context.Context, at time.Time) error {
			calls.Add(1)
			close(entered)
			if at.IsZero() {
				return errors.New("empty cutoff")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		})
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal("failed confirmation was kept", err)
	case <-time.After(10 * time.Second):
		t.Fatal("recovery did not start")
	}
	go func() { done <- second.afterRestore(ctx, sweep) }()
	// Observe actual row-lock contention. A replica must not become ready on
	// the previous receipt while another is consuming expired data.
	limit := time.Now().Add(10 * time.Second)
	for {
		var waiting bool
		err := f.Admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database()
    AND query LIKE '%tracking_restore_receipt%' AND wait_event_type='Lock' AND pid<>pg_backend_pid())`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("replica never waited for retention")
		}
		select {
		case err := <-done:
			t.Fatal("opened before the sweep completed", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if err := first.afterRestore(ctx, sweep); err != nil || calls.Load() != 1 {
		t.Fatal("two sweeps or no recovery", err, calls.Load())
	}
	refresh("REFRESH MATERIALIZED VIEW public.tracking_restore_generation")
	if err := second.afterRestore(ctx, sweep); err != nil || calls.Load() != 2 {
		t.Fatal("second restore was not detected", err, calls.Load())
	}
	refresh("DELETE FROM public.tracking_restore_receipt")
	if err := first.afterRestore(ctx, sweep); err == nil {
		t.Fatal("missing receipt opened the gate")
	}
}

// A backup from before the marker cannot contain its source receipt.
// The restore owner must migrate and refresh before starting the service.
func TestPreMarkerUpgradeRequiresTheDocumentedOwnerRefresh(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "fixture")
	ctx := t.Context()
	older := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if name != "schema_min_supported" && name >= "000790" {
			continue
		}
		b, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		older[name] = &fstest.MapFile{Data: b}
	}
	f := orgtest.NewWithMigrations(t, older)
	calls := 0
	sweep := func(context.Context, time.Time) error { calls++; return nil }
	// Only the owner can inspect both sides of a migration here. The actual
	// service-login gate and refusal of REFRESH are exercised separately.
	store := &RetentionPGStore{Pool: f.Admin}
	if err := store.afterRestore(ctx, sweep); err != nil || calls != 0 {
		t.Fatal("preceding schema broke", err)
	}
	if _, err := migratetest.Apply(ctx, f.AdminDSN, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if err := store.afterRestore(ctx, sweep); err != nil || calls != 0 {
		t.Fatal("normal upgrade treated as a restore", err)
	}
	if _, err := f.Admin.Exec(ctx, `REFRESH MATERIALIZED VIEW public.tracking_restore_generation`); err != nil {
		t.Fatal(err)
	}
	if err := store.afterRestore(ctx, sweep); err != nil || calls != 1 {
		t.Fatal("owner refresh left the copy open", err, calls)
	}
}
