//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/runtimegrants"
)

const (
	privateDeleted = "00000000-0000-4000-8000-0000000000a1"
	privateKept    = "00000000-0000-4000-8000-0000000000a2"
	privateOld     = "00000000-0000-4000-8000-0000000000a3"
)

// What an account still holds, table by table. Fences without content are not
// counted (B-BR-PR12a).
var privateContent = map[string]string{
	"ledger_records":    "NOT deleted OR payload<>'{}' OR occurred_at<>'epoch' OR vehicle_id<>'00000000-0000-0000-0000-000000000000'",
	"ledger_operations": "true",
	"ledger_segments":   "true",
	"ledger_gaps":       "true",
	"ledger_reports":    "true",
	"ledger_consent":    "mask<>0",
	"alert_rules":       "NOT deleted OR payload<>'{}'",
	"alert_operations":  "true",
	"alert_inbox":       "true",
	"alert_push_tokens": "true",
}

func seedPrivateData(t *testing.T, pool *pgxpool.Pool, account, status string, records int) {
	t.Helper()
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1::uuid,'synthetic-'||$1,$2)`, account, status)
	exec(`INSERT INTO ledger_records(account_id,dataset,id,vehicle_id,occurred_at,payload)
		SELECT $1::uuid,'expense',gen_random_uuid(),$1::uuid,now(),'{"note":"synthetic"}' FROM generate_series(1,$2::int)`, account, records)
	hash := strings.Repeat("a", 64)
	exec(`INSERT INTO ledger_operations(account_id,operation_id,payload_hash,receipt) VALUES($1,gen_random_uuid(),$2,'{}')`, account, hash)
	exec(`INSERT INTO ledger_segments(account_id,vehicle_id,segment_no,reason) VALUES($1::uuid,$1::uuid,2,'reset')`, account)
	exec(`INSERT INTO ledger_gaps(account_id,gap_id,vehicle_id,note) VALUES($1::uuid,gen_random_uuid(),$1::uuid,'synthetic note')`, account)
	exec(`INSERT INTO ledger_reports(account_id,year,month,timezone,totals) VALUES($1,2026,1,'UTC','{}')`, account)
	exec(`INSERT INTO ledger_consent(account_id,mask) VALUES($1,7)`, account)
	exec(`INSERT INTO alert_rules(account_id,rule_id,payload) VALUES($1,gen_random_uuid(),'{"synthetic":1}')`, account)
	// A rule the owner had already deleted keeps its content until erasure.
	exec(`INSERT INTO alert_rules(account_id,rule_id,payload,deleted) VALUES($1,gen_random_uuid(),'{"synthetic":1}',true)`, account)
	exec(`INSERT INTO alert_operations(account_id,operation_id,payload_hash,receipt) VALUES($1,gen_random_uuid(),$2,'{}')`, account, hash)
	exec(`INSERT INTO alert_inbox(account_id,inbox_id,rule_id,payload) VALUES($1,gen_random_uuid(),gen_random_uuid(),'{}')`, account)
	exec(`INSERT INTO alert_push_tokens(account_id,token) VALUES($1,'synthetic-token')`, account)
}

func privateHeld(t *testing.T, pool *pgxpool.Pool, account string) map[string]int {
	t.Helper()
	held := map[string]int{}
	for table, content := range privateContent {
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM `+table+` WHERE account_id=$1 AND (`+content+`)`, account).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			held[table] = n
		}
	}
	return held
}

// workerLogin is the database URL of the worker: the owner, or in script mode a
// login provisioned only by infra/db/runtime-role.sql (EDR-365).
func workerLogin(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	dsn := pool.Config().ConnString()
	if os.Getenv("ANPFUEL_TEST_RUNTIME_GRANTS") != "script" {
		return dsn
	}
	random := make([]byte, 18)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	role, secret := "worker_runtime_"+hex.EncodeToString(random[:6]), hex.EncodeToString(random[6:])
	name := pgx.Identifier{role}.Sanitize()
	if _, err := pool.Exec(t.Context(), "CREATE ROLE "+name+" LOGIN PASSWORD '"+secret+"'"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DROP OWNED BY "+name+"; DROP ROLE "+name); err != nil {
			t.Error(err)
		}
	})
	script, err := os.ReadFile(filepath.Join("..", "..", "..", runtimegrants.ScriptPath))
	if err != nil {
		t.Fatal(err)
	}
	sql, err := runtimegrants.ForRole(script, role)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	parsed.User = url.UserPassword(role, secret)
	return parsed.String()
}

// startWorker runs the real worker process (run()) and returns its log. env adds
// test-only variables, which TestWorkerHelperProcess reads.
func startWorker(t *testing.T, dsn string, env ...string) func() []byte {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerHelperProcess$")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "ANPFUEL_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "ANPFUEL_WORKER_HELPER=1", "ANPFUEL_ENV=development", "ANPFUEL_ANP_DISCOVERY_ENABLED=false",
		"ANPFUEL_DATABASE_URL="+dsn, "ANPFUEL_METRICS_ADDR=", "ANPFUEL_CANONICAL_HOST=test.invalid", "ANPFUEL_CURSOR_SECRET="+strings.Repeat("synthetic", 8))
	cmd.Env = append(cmd.Env, env...)
	path := filepath.Join(t.TempDir(), "worker.log")
	log, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	read := func() []byte {
		data, _ := os.ReadFile(path)
		return data
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Errorf("worker did not drain: %v\n%s", err, read())
		}
		log.Close()
	})
	return read
}

// The real worker erases the ledger and the alerts of a deleted account
// (B-BR-PR12a): a large ledger takes more than one pass without holding the
// alerts, a failure keeps the request pending, a rerun ends it, another account
// is untouched and an account whose deletion an earlier release completed is
// only counted, apart from the older ones when it was requested since the rule.
func TestWorkerErasesTheLedgerAndAlertsOfADeletedAccount(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	seedPrivateData(t, pool, privateDeleted, "deleted", 25_000)
	seedPrivateData(t, pool, privateKept, "active", 3)
	seedPrivateData(t, pool, privateOld, "deleted", 3)
	exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at,completed_at) VALUES($1,'2026-12-24T10:00:00Z',now(),now())`, privateOld)
	exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at) VALUES($1,now(),'2000-01-01')`, privateDeleted)
	kept, old := privateHeld(t, pool, privateKept), privateHeld(t, pool, privateOld)
	if len(kept) != len(privateContent) || len(old) != len(privateContent) {
		t.Fatalf("seed: kept %v old %v", kept, old)
	}

	log := startWorker(t, workerLogin(t, pool))
	await := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(60 * time.Second); !done(); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: still %v\n%s", what, privateHeld(t, pool, privateDeleted), log())
			}
		}
	}
	// passed waits for the end of the pass that claimed the due request.
	passed := func() (completed bool) {
		t.Helper()
		await("erasure pass", func() bool {
			var ended bool
			if err := pool.QueryRow(ctx, `SELECT lease_nonce IS NULL AND next_attempt_at>'2001-01-01', completed_at IS NOT NULL
				FROM account_erasure_requests WHERE account_id=$1`, privateDeleted).Scan(&ended, &completed); err != nil {
				t.Fatal(err)
			}
			return ended
		})
		return completed
	}
	again := func(dedupe string) bool {
		t.Helper()
		exec(`UPDATE account_erasure_requests SET next_attempt_at='2000-01-01' WHERE account_id=$1`, privateDeleted)
		if _, err := jobs.Enqueue(ctx, pool, "account-erasure-reconcile", []byte(`{"version":1}`), dedupe, 1, time.Time{}); err != nil {
			t.Fatal(err)
		}
		return passed()
	}

	if passed() {
		t.Fatalf("completed while data is left: %v", privateHeld(t, pool, privateDeleted))
	}
	// Unfinished work is not a failed attempt, or the job would die waiting.
	await("end of the first job", func() bool {
		var done, failed int
		if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='done'), count(*) FILTER (WHERE last_error IS NOT NULL AND last_error<>'')
			FROM job_queue WHERE kind='account-erasure-reconcile'`).Scan(&done, &failed); err != nil {
			t.Fatal(err)
		}
		if failed != 0 {
			t.Fatalf("a pending pass failed its job\n%s", log())
		}
		return done > 0
	})
	if held := privateHeld(t, pool, privateDeleted); held["ledger_records"] == 0 || held["ledger_records"] >= 25_000 {
		t.Fatalf("one pass must erase a bounded part: %v", held)
	} else if held["alert_rules"]+held["alert_operations"]+held["alert_inbox"]+held["alert_push_tokens"] != 0 {
		t.Fatalf("the alerts waited for the ledger: %v", held)
	}
	exec(`INSERT INTO alert_push_tokens(account_id,token) VALUES($1,'synthetic-token')`, privateDeleted)
	exec(`CREATE FUNCTION synthetic_refusal() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''synthetic failure''; END'`)
	exec(`CREATE TRIGGER synthetic_refusal BEFORE DELETE ON alert_push_tokens FOR EACH STATEMENT EXECUTE FUNCTION synthetic_refusal()`)
	if again("synthetic-failing-pass") {
		t.Fatal("an injected failure must keep the request pending")
	}
	if held := privateHeld(t, pool, privateDeleted); held["alert_push_tokens"] != 1 || held["ledger_records"] != 0 {
		t.Fatalf("after the failing pass: %v", held)
	}
	exec(`DROP TRIGGER synthetic_refusal ON alert_push_tokens`)
	if !again("synthetic-final-pass") {
		t.Fatalf("the rerun must end the request\n%s", log())
	}
	if held := privateHeld(t, pool, privateDeleted); len(held) != 0 {
		t.Fatalf("survived the erasure: %v", held)
	}

	await("count of old deleted accounts", func() bool { return bytes.Contains(log(), []byte("account-erasure.survivors")) })
	for _, line := range bytes.Split(log(), []byte("\n")) {
		if bytes.Contains(line, []byte("account-erasure.survivors")) {
			for _, want := range []string{`"accounts_with_data":1`, `"with_ledger":1`, `"with_alerts":1`, `"complete":true`, `"completed_since_rule":1`} {
				if !bytes.Contains(line, []byte(want)) {
					t.Fatalf("no %s in %s", want, line)
				}
			}
		}
	}
	if bytes.Contains(log(), []byte(privateOld)) || bytes.Contains(log(), []byte("synthetic-token")) {
		t.Fatal("the worker log names an account or a token")
	}
	for account, before := range map[string]map[string]int{privateKept: kept, privateOld: old} {
		after := privateHeld(t, pool, account)
		for table, n := range before {
			if after[table] != n {
				t.Fatalf("account %s lost %s: %v", account, table, after)
			}
		}
	}
}

// A deletion requested before B-BR-PR12a whose request is still open ends
// without touching the ledger or the alerts: that erasure is the owner's
// decision. The daily line reports it, also on a day whose retention run
// already happened under the previous release.
func TestWorkerLeavesTheDataOfADeletionOlderThanTheRule(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	seedPrivateData(t, pool, privateOld, "deleted", 3)
	before := privateHeld(t, pool, privateOld)
	exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at) VALUES($1,'2026-06-01T00:00:00Z','2000-01-01')`, privateOld)
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-waiting','deleted')`, privateKept)
	exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at) VALUES($1,'2026-07-01T00:00:00Z','2100-01-01')`, privateKept)
	if _, err := jobs.Enqueue(ctx, pool, "privacy-retention", []byte(`{"version":1}`),
		"schedule:privacy-retention-daily:"+jobs.Period(24*time.Hour, time.Now()), 1, time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	log := startWorker(t, workerLogin(t, pool))
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		var completed bool
		if err := pool.QueryRow(ctx, `SELECT completed_at IS NOT NULL FROM account_erasure_requests WHERE account_id=$1`, privateOld).Scan(&completed); err != nil {
			t.Fatal(err)
		}
		if completed && bytes.Contains(log(), []byte(`"account-erasure.survivors"`)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("completed=%v\n%s", completed, log())
		}
	}
	after := privateHeld(t, pool, privateOld)
	for table, n := range before {
		if after[table] != n {
			t.Fatalf("an old deletion lost %s: %v", table, after)
		}
	}
	logger, output := testLogger(t)
	if err := (erasedAccountSurvivors{pool: pool, logger: logger}).Handle(ctx, jobs.Job{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"accounts_with_data":1`, `"open_requests":1`, `"open_before_rule":1`, `"oldest_open_hours":`, `"completed_since_rule":0`} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("no %s in %s", want, output.String())
		}
	}
}
