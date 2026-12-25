//go:build integration

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The real worker of the joined tree enqueues the schedules of both branches on
// its first tick, and each job is claimed and finished.
func TestJoinedWorkerRunsTheSchedulesOfBothBranches(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()

	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerHelperProcess$")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "ANPFUEL_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "ANPFUEL_WORKER_HELPER=1", "ANPFUEL_ENV=development", "ANPFUEL_ANP_DISCOVERY_ENABLED=false",
		"ANPFUEL_DATABASE_URL="+workerLogin(t, pool), "ANPFUEL_METRICS_ADDR=", "ANPFUEL_CANONICAL_HOST=test.invalid",
		"ANPFUEL_CURSOR_SECRET="+strings.Repeat("synthetic", 8),
		"ANPFUEL_COINS_ENABLED=true", "ANPFUEL_FORUM_ENABLED=true", "ANPFUEL_DRIVER_ENABLED=true", "ANPFUEL_ENTERPRISE_ENABLED=true")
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
	said := func() []byte { data, _ := os.ReadFile(path); return data }
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Errorf("worker did not drain: %v\n%s", err, said())
		}
	})

	schedules := []string{
		"suggestion-verify-hourly", "evidence-sweep-every-minute", "account-erasure-survivors-daily", "coins-sweep-every-minute",
		"account-erasure-every-minute", "account-provider-revoke-every-minute", "privacy-retention-daily",
		"privacy-training-reconcile-every-minute", "privacy-training-sweep-every-minute", "forum-bulletin-reconcile-daily",
		"driver-report-snapshot-cleanup-daily", "helpdesk-sweep-every-five-minutes",
		"consensus-boundary-every-five-minutes",
	}
	state := func() (missing []string, others []string) {
		for _, name := range schedules {
			var n int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE status='done' AND dedupe_key LIKE '%'||$1||'%'`, name).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				missing = append(missing, name)
			}
		}
		rows, err := pool.Query(ctx, `SELECT kind||' '||status||' '||coalesce(dedupe_key,'')||' '||last_error FROM job_queue WHERE status<>'done'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			others = append(others, line)
		}
		return missing, others
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		missing, others := state()
		if len(missing) == 0 && len(others) == 0 {
			return
		}
		if time.Now().After(deadline) {
			var keys []string
			if err := pool.QueryRow(ctx, `SELECT array_agg(coalesce(dedupe_key, kind) ORDER BY kind) FROM job_queue`).Scan(&keys); err != nil {
				t.Fatal(err)
			}
			t.Fatalf("not done: %v\nunfinished: %v\nqueued: %v\n%s", missing, others, keys, said())
		}
	}
}
