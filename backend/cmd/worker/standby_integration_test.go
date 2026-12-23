//go:build integration

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/standbytest"
)

func TestWorkerHelperProcess(t *testing.T) {
	if os.Getenv("ANPFUEL_WORKER_HELPER") != "1" {
		return
	}
	standbyWait = 200 * time.Millisecond
	if err := run(); err != nil && !strings.Contains(err.Error(), "context canceled") {
		t.Fatal(err)
	}
}

// The real worker beside a standby writes nothing, says so once and starts to
// work when the standby is promoted, in the same process.
func TestWorkerBesideAStandbyWaitsForItsPromotion(t *testing.T) {
	pair := standbytest.Start(t)
	if _, err := migrate.Apply(t.Context(), pair.Primary, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	pair.CatchUp(t)

	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerHelperProcess$")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "ANPFUEL_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "ANPFUEL_WORKER_HELPER=1", "ANPFUEL_ENV=development", "ANPFUEL_ANP_DISCOVERY_ENABLED=false",
		"ANPFUEL_DATABASE_URL="+pair.Standby, "ANPFUEL_METRICS_ADDR=", "ANPFUEL_CANONICAL_HOST=test.invalid", "ANPFUEL_CURSOR_SECRET="+strings.Repeat("synthetic", 8))
	path := filepath.Join(t.TempDir(), "worker.log")
	log, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	written := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	awaitLine := func(code string) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); !bytes.Contains(written(), []byte(code)); time.Sleep(50 * time.Millisecond) {
			select {
			case err := <-ended:
				t.Fatalf("the worker ended: %v\n%s", err, written())
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s in 30 s:\n%s", code, written())
			}
		}
	}

	awaitLine("worker.database-standby")
	time.Sleep(2 * time.Second) // ten more checks
	if lines := bytes.Count(written(), []byte("\n")); lines != 1 {
		t.Fatalf("%d log lines beside a standby, want one:\n%s", lines, written())
	}

	pair.Promote(t)
	awaitLine("worker.started")
	conn, err := pgx.Connect(t.Context(), pair.Standby)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	for deadline, scheduled := time.Now().Add(30*time.Second), 0; scheduled == 0; time.Sleep(100 * time.Millisecond) {
		if err := conn.QueryRow(t.Context(), `SELECT count(*) FROM job_queue`).Scan(&scheduled); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no schedule was enqueued after the promotion:\n%s", written())
		}
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("shutdown: %v\n%s", err, written())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the worker did not stop")
	}
}
