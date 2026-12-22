//go:build integration

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/e2e"
)

// TestProductJourneys uses every product from start to end through the real
// API and worker, both logged in with the runtime role of production. The
// journeys and the simulated providers live in internal/e2e; cmd/e2e runs the
// same journeys against another address.
func TestProductJourneys(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_e2e")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	pool, err := pgxpool.New(t.Context(), ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	operator := e2e.Operator{Pool: pool}
	if err := operator.Seed(t.Context()); err != nil {
		t.Fatal(err)
	}

	setting := func(name string) string { return os.Getenv("ANPFUEL_TEST_STORAGE_" + name) }
	stack, err := e2e.NewStack(t.Context(), t.TempDir(), e2e.StackOptions{
		ProviderOptions: e2e.ProviderOptions{Storage: setting("ENDPOINT"), Bucket: setting("BUCKET")},
		StorageRegion:   setting("REGION"), StorageAccess: setting("ACCESS_KEY_ID"), StorageSecret: setting("SECRET_ACCESS_KEY"),
	})
	if err != nil {
		t.Fatal(err)
	}
	contract, err := e2e.LoadContract(filepath.Join("..", "..", "..", "contracts", "openapi", "commercial-v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	target := &e2e.Target{Stack: stack, Operator: operator, Contract: contract}
	t.Run("stack", func(t *testing.T) {
		api, env := startAPIProcess(t, login.dsn(t, ownerDSN), stack.Env()...)
		startWorkerProcess(t, env, pool)
		target.API = api.base
		for _, journey := range e2e.Journeys() {
			t.Run(journey.Name, func(t *testing.T) { journey.Run(t, target) })
		}
	})
	// The API and the worker have drained.
	for _, check := range target.AfterStop {
		check(t)
	}
	stack.Provider.CheckIsolation(t)
}

// startWorkerProcess builds and runs the real worker with the settings of an
// API process until the test ends. It returns once the worker has queued its
// schedules: before that a signal would end it without a drain.
func startWorkerProcess(t *testing.T, env []string, owner *pgxpool.Pool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker")
	if out, err := exec.CommandContext(context.Background(), "go", "build", "-o", path, "../worker").CombinedOutput(); err != nil {
		t.Fatalf("worker build: %v: %s", err, out)
	}
	log, err := os.Create(filepath.Join(t.TempDir(), "worker.log"))
	if err != nil {
		t.Fatal(err)
	}
	worker := exec.Command(path)
	worker.Env, worker.Stdout, worker.Stderr = env, log, log
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer log.Close()
		_ = worker.Process.Signal(syscall.SIGTERM)
		if err := worker.Wait(); err != nil {
			t.Errorf("worker did not drain: %v", err)
		}
		if t.Failed() {
			said, _ := os.ReadFile(log.Name())
			t.Logf("worker log: %.20000s", said)
		}
	})
	e2e.Eventually(t, 30*time.Second, "the worker queued nothing", func() bool {
		var working bool
		if err := owner.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM job_queue)").Scan(&working); err != nil {
			t.Fatal(err)
		}
		return working
	})
}
