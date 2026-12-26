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
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	coinsjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/standbytest"
)

func TestWorkerHelperProcess(t *testing.T) {
	if os.Getenv("ANPFUEL_WORKER_HELPER") != "1" {
		return
	}
	standbyWait = 200 * time.Millisecond
	if since := os.Getenv("ANPFUEL_WORKER_ACCOUNT_RETENTION_SINCE"); since != "" {
		var err error
		if accountRetentionSince, err = time.Parse(time.RFC3339, since); err != nil {
			t.Fatal(err)
		}
	}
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
	leaveCoinsWork(t, pair.Primary)
	pair.CatchUp(t)

	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerHelperProcess$")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "ANPFUEL_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "ANPFUEL_WORKER_HELPER=1", "ANPFUEL_ENV=development", "ANPFUEL_ANP_DISCOVERY_ENABLED=false", "ANPFUEL_COINS_ENABLED=true",
		// The check of the sources is on. A proxy that refuses keeps it from the network after the promotion.
		"ANPFUEL_SOURCE_HEALTH_ENABLED=true", "HTTPS_PROXY=http://127.0.0.1:1",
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
	waiting, err := pgx.Connect(t.Context(), pair.Standby)
	if err != nil {
		t.Fatal(err)
	}
	var checks int
	if err := waiting.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM source_checks) + (SELECT count(*) FROM job_queue WHERE kind = 'source-health')`).Scan(&checks); err != nil || checks != 0 {
		t.Fatalf("%d checks of the sources beside a standby (%v)", checks, err)
	}
	_ = waiting.Close(t.Context())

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
	awaitCoinsWork(t, conn, written)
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

// The coins visits that a primary leaves unfinished.
const (
	coinsToSettle  = "c0000000-0000-4000-8000-000000000001"
	coinsToRelease = "c0000000-0000-4000-8000-000000000002"
	coinsToForget  = "c0000000-0000-4000-8000-000000000003"
)

// leaveCoinsWork is what a primary that died can leave of Abastevo Coins: one
// visit whose creation was postponed, one to settle, one to release and one to
// forget.
func leaveCoinsWork(t *testing.T, dsn string) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	w := coinsWorkerOn(t, pool, true)
	_, contributor := w.driver()
	board := func() (capture, price string) {
		t.Helper()
		capture, prices := w.board(contributor, "GASOLINE_REGULAR")
		if err := w.admit(prices[0]); err != nil {
			t.Fatal(err)
		}
		return capture, prices[0]
	}
	w.coins.Enabled = false // so that the price commits without its visit
	_, postponed := board()
	w.coins.Enabled = true
	payload, dedupe, err := coinsjobs.VisitJob(postponed)
	if err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		return enqueueCoinsVisit(t.Context(), tx, coinsjobs.VisitKind, payload, dedupe)
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{coinsToSettle, coinsToRelease, coinsToForget} {
		capture, _ := board()
		w.exec(`UPDATE coin_visits SET id=$1 WHERE capture_id=$2`, id, capture)
	}
	w.exec(`UPDATE coin_visits SET settle_after=now()-interval '1 second' WHERE id=$1`, coinsToSettle)
	w.exec(`UPDATE coin_visits SET state='PENDING', coins=20, settled_at=now(), release_at=received_at+interval '1 second', settle_after=now() WHERE id=$1`, coinsToRelease)
	w.exec(`UPDATE coin_visits SET state='CLOSED', reason='recent-price', settled_at=now(), closed_at=now(), received_at=now()-interval '91 days' WHERE id=$1`, coinsToForget)
}

// awaitCoinsWork proves that the promoted server finishes all of it once
// (B-BR-COIN-08, -12, -14 and -20).
func awaitCoinsWork(t *testing.T, conn *pgx.Conn, written func() []byte) {
	t.Helper()
	const question = `SELECT
		(SELECT count(*) FROM coin_visits WHERE state='OPEN'),
		(SELECT count(*) FROM coin_visits WHERE id=$1 AND state='PENDING' AND coins=20 AND review_state='WAITING'),
		(SELECT count(*) FROM coin_visits v JOIN coin_ledger l ON l.visit_id=v.id JOIN coin_accounts a ON a.account_id=v.account_id
			WHERE v.id=$2 AND v.state='CREDITED' AND l.kind='EARN' AND l.coins=20 AND a.balance=20),
		(SELECT count(*) FROM coin_visits WHERE id=$3 AND station_id IS NULL AND capture_id IS NULL)`
	want, got := [4]int{1, 1, 1, 1}, [4]int{}
	for deadline := time.Now().Add(60 * time.Second); got != want; time.Sleep(200 * time.Millisecond) {
		if err := conn.QueryRow(t.Context(), question, coinsToSettle, coinsToRelease, coinsToForget).Scan(&got[0], &got[1], &got[2], &got[3]); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("coins created, settled, credited, forgotten: %v, want %v:\n%s", got, want, written())
		}
	}
}
