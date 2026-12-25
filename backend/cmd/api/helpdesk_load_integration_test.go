//go:build integration

package main

// Load of the help reports: opt-in with ANPFUEL_HELPDESK_LOAD=1, skipped
// otherwise. See "Help reports: contract and load tests" in backend/README.md.
//
// The real API process runs with the processor count and memory limit of
// production over a database that already holds years of reports. People list,
// read, answer and upload at rising concurrency. The test fails when an answer
// is anything but success or a documented 429/503 with Retry-After, when an
// action does not succeed on retry, when a helpdesk table is read whole, when an
// accepted action is missing or doubled, or when the process outgrows its
// memory. Latencies are reported, not asserted: they belong to the machine.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

const (
	loadReply        = "Synthetic reply sent under load."
	loadOpenPerActor = 3
	// The memory limit of the API container in production.
	loadMemoryLimit = 1 << 30
	loadAccessAge   = 10 * time.Minute
)

type loadSettings struct {
	accounts, reports, rounds, minimum, actors int
	levels                                     []int
}

func loadNumber(t *testing.T, key string, fallback int) int {
	t.Helper()
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		t.Fatalf("%s must be a positive number", key)
	}
	return value
}

func readLoadSettings(t *testing.T) loadSettings {
	t.Helper()
	settings := loadSettings{
		accounts: loadNumber(t, "ANPFUEL_HELPDESK_LOAD_ACCOUNTS", 5000),
		reports:  loadNumber(t, "ANPFUEL_HELPDESK_LOAD_REPORTS", 40000),
		rounds:   loadNumber(t, "ANPFUEL_HELPDESK_LOAD_ROUNDS", 10),
		minimum:  loadNumber(t, "ANPFUEL_HELPDESK_LOAD_MINIMUM", 600),
	}
	levels := os.Getenv("ANPFUEL_HELPDESK_LOAD_LEVELS")
	if levels == "" {
		levels = "10,50,100,200"
	}
	for _, item := range strings.Split(levels, ",") {
		level, err := strconv.Atoi(strings.TrimSpace(item))
		if err != nil || level < 1 {
			t.Fatal("ANPFUEL_HELPDESK_LOAD_LEVELS is a list of positive numbers")
		}
		settings.levels = append(settings.levels, level)
	}
	// Each person does one thing at a time, so there are more people than workers.
	settings.actors = loadNumber(t, "ANPFUEL_HELPDESK_LOAD_ACTORS", 2*slices.Max(settings.levels))
	if settings.actors < slices.Max(settings.levels) {
		t.Fatal("ANPFUEL_HELPDESK_LOAD_ACTORS must reach the largest level")
	}
	return settings
}

// loadBucket is the bucket of profileBucket with room for the uploaded parts: a
// volume of the container, removed with it, in place of its small memory disk.
func loadBucket(t *testing.T) *config.R2Config {
	t.Helper()
	const minio = "bitnamilegacy/minio@sha256:451fe6858cb770cc9d0e77ba811ce287420f781c7c1b806a386f6896471a349c"
	const mc = "bitnamilegacy/minio-client@sha256:00dcc4e58ada0df45bb7d9ee435af98295f96c27c3c68292ce78ec700a87b511"
	const bucket = "helpdesk-load-test"
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	user, secret := rand.Text(), rand.Text()
	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--name", "helpdesk-load-"+syntheticHex(t, 6),
		"-p", "127.0.0.1::9000", "--memory", "1g", "--cpus", "2", "--user", "0:0", "-v", "/data",
		"--entrypoint", "/opt/bitnami/minio/bin/minio",
		"-e", "MINIO_ROOT_USER="+user, "-e", "MINIO_ROOT_PASSWORD="+secret, minio, "server", "/data").Output()
	if err != nil {
		t.Fatal("start disposable MinIO", err)
	}
	id := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		stop, release := context.WithTimeout(context.Background(), time.Minute)
		defer release()
		if err := exec.CommandContext(stop, "docker", "stop", id).Run(); err != nil {
			t.Error("stop disposable MinIO", err)
		}
	})
	port, err := exec.CommandContext(ctx, "docker", "port", id, "9000").Output()
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + strings.TrimSpace(string(port))
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		response, err := client.Get(endpoint + "/minio/health/ready")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("MinIO did not start")
		case <-time.After(200 * time.Millisecond):
		}
	}
	if err := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "container:"+id, "--entrypoint", "sh", mc,
		"-c", `mc alias set local http://127.0.0.1:9000 "$1" "$2" && mc mb "local/$3"`, "sh", user, secret, bucket).Run(); err != nil {
		t.Fatal("create the disposable bucket", err)
	}
	return &config.R2Config{Endpoint: endpoint, Bucket: bucket, Region: "us-east-1", AccessKeyID: user, SecretAccessKey: secret}
}

// startLoadAPI is startAPIProcess with the process identifier, to measure its
// memory, and an explicit stop. The log stays out of the test output.
func startLoadAPI(t *testing.T, databaseURL string, extra ...string) (base string, pid int, stop func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	command := exec.Command(os.Args[0], "-test.run=^TestAPIHelperProcess$", "-test.timeout=0")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "ANPFUEL_") {
			command.Env = append(command.Env, item)
		}
	}
	command.Env = append(command.Env, "ANPFUEL_ANP_DISCOVERY_ENABLED=false", "ANPFUEL_API_HELPER=1",
		"ANPFUEL_ENV=development", "ANPFUEL_DATABASE_URL="+databaseURL, "ANPFUEL_HTTP_ADDR="+address,
		"ANPFUEL_METRICS_ADDR=", "ANPFUEL_CANONICAL_HOST=test.invalid",
		"ANPFUEL_CURSOR_SECRET="+strings.Repeat("synthetic", 8))
	command.Env = append(command.Env, extra...)
	log, err := os.Create(filepath.Join(t.TempDir(), "api.log"))
	if err != nil {
		t.Fatal(err)
	}
	command.Stdout, command.Stderr = log, log
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(func() {
		_ = command.Process.Signal(syscall.SIGTERM)
		if err := command.Wait(); err != nil {
			t.Errorf("API did not drain: %v", err)
		}
		log.Close()
	})
	t.Cleanup(stop)
	base = "http://" + address
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(time.Minute)
	for {
		response, err := client.Get(base + "/health/live")
		if err == nil {
			response.Body.Close()
			return base, command.Process.Pid, stop
		}
		if time.Now().After(deadline) {
			data, _ := os.ReadFile(log.Name())
			t.Fatalf("API did not start: %s", data)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// processMemory reads one size of /proc/<pid>/status in bytes.
func processMemory(pid int, field string) int64 {
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(status), "\n") {
		if rest, ok := strings.CutPrefix(line, field+":"); ok {
			kilobytes, _ := strconv.ParseInt(strings.Fields(rest)[0], 10, 64)
			return kilobytes << 10
		}
	}
	return 0
}

func machine() string {
	first := func(path, prefix string) string {
		data, _ := os.ReadFile(path)
		for _, line := range strings.Split(string(data), "\n") {
			if rest, ok := strings.CutPrefix(line, prefix); ok {
				return strings.TrimSpace(strings.TrimLeft(rest, "\t :"))
			}
		}
		return "?"
	}
	load, _ := os.ReadFile("/proc/loadavg")
	return fmt.Sprintf("%s, %d threads, memory %s (%s available), swap free %s, load average %s",
		first("/proc/cpuinfo", "model name"), runtime.NumCPU(), first("/proc/meminfo", "MemTotal"),
		first("/proc/meminfo", "MemAvailable"), first("/proc/meminfo", "SwapFree"), strings.TrimSpace(string(load)))
}

// loadPerson is one of the people of the run: the phone's session, or the
// session of a computer, and their open reports.
type loadPerson struct {
	ip      string
	key     string
	proof   map[string]any
	screen  bool
	signed  time.Time
	reports []string
	account string
}

type loadRun struct {
	base     string
	client   *http.Client
	contract *helpdeskContract

	mu       sync.Mutex
	latency  map[string][]time.Duration
	refused  map[string]int
	failures []string

	requests, replies, uploads, parts atomic.Int64
}

func (l *loadRun) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.latency, l.refused = map[string][]time.Duration{}, map[string]int{}
	l.requests.Store(0)
}

func (l *loadRun) fail(format string, values ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.failures) < 20 {
		l.failures = append(l.failures, fmt.Sprintf(format, values...))
	}
}

// call performs one action until it succeeds: a documented 429 or 503 with
// Retry-After is waited out and sent again, anything else is a failure. The
// operation is "METHOD /path/of/the/contract", or empty outside the helpdesk.
func (l *loadRun) call(name, operation, method, path, ip, contentType string, body []byte, want int) (map[string]any, bool) {
	deadline := time.Now().Add(3 * time.Minute)
	for {
		request, err := http.NewRequest(method, l.base+path, bytes.NewReader(body))
		if err != nil {
			l.fail("%s: %v", name, err)
			return nil, false
		}
		request.Header.Set("X-Forwarded-For", ip)
		request.Header.Set("Content-Type", contentType)
		start := time.Now()
		response, err := l.client.Do(request)
		if err != nil {
			l.fail("%s: %v", name, err)
			return nil, false
		}
		data, err := io.ReadAll(response.Body)
		response.Body.Close()
		took := time.Since(start)
		l.requests.Add(1)
		if err != nil {
			l.fail("%s: %v", name, err)
			return nil, false
		}
		out := map[string]any{}
		_ = json.Unmarshal(data, &out)
		if operation != "" {
			if err := documentedAnswer(l.contract.operations[operation].op, response, data); err != nil {
				l.fail("%s: %v: %.200s", name, err, data)
				return nil, false
			}
		}
		if response.StatusCode == want {
			l.mu.Lock()
			l.latency[name] = append(l.latency[name], took)
			l.mu.Unlock()
			return out, true
		}
		after, _ := strconv.Atoi(response.Header.Get("Retry-After"))
		if (response.StatusCode != 429 && response.StatusCode != 503) || after < 1 {
			l.fail("%s: status %d, Retry-After %q: %.200s", name, response.StatusCode, response.Header.Get("Retry-After"), data)
			return nil, false
		}
		l.mu.Lock()
		l.refused[fmt.Sprintf("%s %d %s", name, response.StatusCode, errorCode(out))]++
		l.mu.Unlock()
		if time.Now().Add(time.Duration(after) * time.Second).After(deadline) {
			l.fail("%s: still refused with %d after three minutes", name, response.StatusCode)
			return nil, false
		}
		time.Sleep(time.Duration(after) * time.Second)
	}
}

func (l *loadRun) post(name, route, ip string, body map[string]any, want int, ids ...string) (map[string]any, bool) {
	raw, err := json.Marshal(body)
	if err != nil {
		l.fail("%s: %v", name, err)
		return nil, false
	}
	operation := ""
	if strings.Contains(route, "/helpdesk") {
		operation = "POST " + route
	}
	return l.call(name, operation, http.MethodPost, filled(route, ids...), ip, "application/json", raw, want)
}

// signIn gives a person a session: the account's, and from it the computer's.
func (l *loadRun) signIn(p *loadPerson) bool {
	logged, ok := l.post("login", "/v1/accounts/keys/login", p.ip, map[string]any{"account_key": p.key}, 200)
	if !ok {
		return false
	}
	p.account = logged["account"].(map[string]any)["account_id"].(string)
	p.proof = session(logged["session"].(map[string]any))
	p.signed = time.Now()
	if !p.screen {
		return true
	}
	made, ok := l.post("computer code", codesRoute, p.ip, p.proof, 201)
	if !ok {
		return false
	}
	opened, ok := l.post("computer session", sessionsRoute, p.ip, map[string]any{"code": made["code"]}, 201)
	if !ok {
		return false
	}
	p.proof = map[string]any{"helpdesk_token": opened["helpdesk_token"]}
	return true
}

// people runs work for every person, a few at a time.
func people(all []*loadPerson, atOnce int, work func(*loadPerson)) {
	var group sync.WaitGroup
	room := make(chan struct{}, atOnce)
	for _, person := range all {
		room <- struct{}{}
		group.Go(func() {
			defer func() { <-room }()
			work(person)
		})
	}
	group.Wait()
}

// seedHistory fills the tables with the history of other accounts, and gives
// each person of the run open and closed reports of their own.
func seedHistory(t *testing.T, owner *pgx.Conn, settings loadSettings, all []*loadPerson) {
	t.Helper()
	accounts := make([]string, len(all))
	for index, person := range all {
		accounts[index] = person.account
	}
	exec := func(statement string, values ...any) {
		t.Helper()
		if _, err := owner.Exec(t.Context(), statement, values...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts (id, alias, status)
		SELECT md5('load-a'||n)::uuid, 'load-'||n, 'active' FROM generate_series(1, $1::int) n`, settings.accounts)
	// One report in twenty waits for support, as many for the person or resolved.
	exec(`INSERT INTO helpdesk_reports (id, account_id, client_token, request_sha256, category, subject, status,
		message_count, created_at, status_changed_at, last_message_at, closed_at)
		SELECT md5('load-r'||n)::uuid, md5('load-a'||(n % $2::int + 1))::uuid, md5('load-t'||n)::uuid, sha256('seed'), 'OTHER',
		  'Synthetic history '||n,
		  CASE n % 20 WHEN 0 THEN 'WAITING_SUPPORT' WHEN 1 THEN 'WAITING_USER' WHEN 2 THEN 'RESOLVED' ELSE 'CLOSED' END,
		  3, at, at, at, CASE WHEN n % 20 > 2 THEN at END
		FROM generate_series(1, $1::int) n, LATERAL (SELECT now() - interval '2 days' - (n % 400) * interval '1 day' AS at) t`,
		settings.reports, settings.accounts)
	exec(`INSERT INTO helpdesk_reports (id, account_id, client_token, request_sha256, category, subject, status,
		message_count, created_at, status_changed_at, last_message_at, closed_at)
		SELECT gen_random_uuid(), a.id, gen_random_uuid(), sha256('seed'), 'MAP', 'Synthetic report '||n,
		  CASE WHEN n <= $2::int THEN 'WAITING_SUPPORT' ELSE 'CLOSED' END, 4, at, at, at, CASE WHEN n > $2::int THEN at END
		FROM unnest($1::uuid[]) a(id), generate_series(1, 10) n, LATERAL (SELECT now() - (n + 1) * interval '1 day' AS at) t`,
		accounts, loadOpenPerActor)
	exec(`INSERT INTO helpdesk_messages (id, report_id, account_id, author, client_token, request_sha256, body, created_at)
		SELECT gen_random_uuid(), r.id, r.account_id, CASE WHEN g % 2 = 0 THEN 'SUPPORT' ELSE 'OWNER' END,
		  gen_random_uuid(), sha256('seed'), repeat('Synthetic history. ', 12), r.created_at + g * interval '1 second'
		FROM helpdesk_reports r, LATERAL generate_series(1, r.message_count) g`)
	// One owner message in four came with a picture. As retention leaves them
	// (B-BR-HELP-10), a file is held for 180 days at most and 30 after its
	// report closed, so most rows of an old table are of removed files.
	exec(`INSERT INTO helpdesk_files (id, account_id, report_id, message_id, client_token, kind, declared_bytes,
		declared_sha256, state, final_key, final_bytes, width, height, created_at, held_until)
		SELECT gen_random_uuid(), m.account_id, m.report_id, m.id, gen_random_uuid(), 'PICTURE', 50000, repeat('a', 64),
		  CASE WHEN held THEN 'READY' ELSE 'REMOVED' END, CASE WHEN held THEN 'helpdesk/seed/'||m.id END,
		  CASE WHEN held THEN 50000 ELSE 0 END, 720, 1600, m.created_at, m.created_at
		FROM (SELECT g.*, g.created_at > now() - interval '180 days'
		    AND (r.closed_at IS NULL OR r.closed_at > now() - interval '30 days') AS held, row_number() OVER () AS n
		  FROM helpdesk_messages g JOIN helpdesk_reports r ON r.id = g.report_id WHERE g.author = 'OWNER') m
		WHERE m.n % 4 = 0`)
	exec(`INSERT INTO helpdesk_web_sessions (token_sha256, account_id, created_at, expires_at)
		SELECT encode(sha256(('load-s'||n)::bytea), 'hex'), md5('load-a'||n)::uuid, now(), now() + interval '1 hour'
		FROM generate_series(1, $1::int) n`, settings.accounts)
	// As autovacuum leaves a table that has been in use.
	exec(`VACUUM ANALYZE`)

	rows, err := owner.Query(t.Context(), `SELECT account_id::text, id::text FROM helpdesk_reports
		WHERE account_id = ANY($1::uuid[]) AND status = 'WAITING_SUPPORT'`, accounts)
	if err != nil {
		t.Fatal(err)
	}
	open := map[string][]string{}
	var account, report string
	if _, err := pgx.ForEachRow(rows, []any{&account, &report}, func() error {
		open[account] = append(open[account], report)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, person := range all {
		person.reports = open[person.account]
		if len(person.reports) != loadOpenPerActor {
			t.Fatalf("a person has %d open reports", len(person.reports))
		}
	}
}

// step performs the n-th action of a level: of twenty, seven lists, seven
// thread reads, three replies and three uploads.
func (l *loadRun) step(p *loadPerson, n int, data []byte, digest string) {
	report := p.reports[n%len(p.reports)]
	token := func() string {
		raw := make([]byte, 16)
		_, _ = rand.Read(raw)
		raw[6], raw[8] = raw[6]&0x0f|0x40, raw[8]&0x3f|0x80
		return fmt.Sprintf("%x-%x-%x-%x-%x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:])
	}
	switch kind := n % 20; {
	case kind < 7:
		l.post("list", listRoute, p.ip, p.proof, 200)
	case kind < 14:
		l.post("read", readRoute, p.ip, p.proof, 200, report)
	case kind < 17:
		// One token however often it is sent: a retry never writes twice.
		if _, ok := l.post("reply", messagesRoute, p.ip, merged(p.proof, reply(token(), loadReply)), 201, report); ok {
			l.replies.Add(1)
		}
	default:
		// One upload in three takes three parts.
		parts := 1
		if n%3 == 0 {
			parts = 3
		}
		declared := merged(p.proof, map[string]any{"client_token": token(), "kind": "RECORDING",
			"bytes": parts * len(data), "sha256": digest})
		reserved, ok := l.post("reserve", filesRoute, p.ip, declared, 201)
		if !ok {
			return
		}
		addresses := partAddresses(reserved)
		if len(addresses) != parts {
			l.fail("reserve: %d parts for %d", len(addresses), parts)
			return
		}
		for _, address := range addresses {
			if _, ok := l.call("part 1 MiB", "PUT "+partRoute, http.MethodPut, address, p.ip,
				"application/octet-stream", data, 204); !ok {
				return
			}
			l.parts.Add(1)
		}
		// Accepted only when every part is recorded.
		if _, ok := l.post("complete", completeRoute, p.ip, p.proof, 202, reserved["file_id"].(string)); ok {
			l.uploads.Add(1)
		}
	}
}

// percentile takes sorted values.
func percentile(values []time.Duration, share float64) time.Duration {
	return values[min(len(values)-1, int(share*float64(len(values))))]
}

func (l *loadRun) report(level, actions int, took time.Duration, peak int64) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out strings.Builder
	fmt.Fprintf(&out, "concurrency %d: %d actions, %d requests in %s = %.0f requests/s, %.0f actions/s; API peak RSS %d MiB\n",
		level, actions, l.requests.Load(), took.Round(time.Millisecond), float64(l.requests.Load())/took.Seconds(),
		float64(actions)/took.Seconds(), peak>>20)
	names := make([]string, 0, len(l.latency))
	for name := range l.latency {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		values := l.latency[name]
		slices.Sort(values)
		round := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
		fmt.Fprintf(&out, "  %-12s n=%-5d p50=%-10s p95=%-10s p99=%-10s max=%s\n", name, len(values),
			round(percentile(values, 0.50)), round(percentile(values, 0.95)), round(percentile(values, 0.99)),
			round(values[len(values)-1]))
	}
	refused := make([]string, 0, len(l.refused))
	for what, count := range l.refused {
		refused = append(refused, fmt.Sprintf("%s: %d", what, count))
	}
	slices.Sort(refused)
	if len(refused) == 0 {
		refused = []string{"none"}
	}
	fmt.Fprintf(&out, "  refused and retried: %s", strings.Join(refused, "; "))
	return out.String()
}

type tableReads struct{ whole, indexed int64 }

func helpdeskReads(t *testing.T, owner *pgx.Conn) map[string]tableReads {
	t.Helper()
	if _, err := owner.Exec(t.Context(), `SELECT pg_stat_clear_snapshot()`); err != nil {
		t.Fatal(err)
	}
	rows, err := owner.Query(t.Context(), `SELECT relname::text, coalesce(seq_scan, 0), coalesce(idx_scan, 0)
		FROM pg_stat_user_tables WHERE relname LIKE 'helpdesk\_%' ORDER BY relname`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]tableReads{}
	var name string
	var reads tableReads
	if _, err := pgx.ForEachRow(rows, []any{&name, &reads.whole, &reads.indexed}, func() error {
		out[name] = reads
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// indexReads counts the scans and the entries read of each helpdesk index.
func indexReads(t *testing.T, owner *pgx.Conn) map[string][2]int64 {
	t.Helper()
	rows, err := owner.Query(t.Context(), `SELECT indexrelname::text, idx_scan, idx_tup_read
		FROM pg_stat_user_indexes WHERE relname LIKE 'helpdesk\_%'`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][2]int64{}
	var name string
	var scans, entries int64
	if _, err := pgx.ForEachRow(rows, []any{&name, &scans, &entries}, func() error {
		out[name] = [2]int64{scans, entries}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func indexUse(before, after map[string][2]int64) string {
	var out []string
	for name, now := range after {
		if scans := now[0] - before[name][0]; scans > 0 {
			out = append(out, fmt.Sprintf("%s %d scans of %d entries", name, scans, (now[1]-before[name][1])/scans))
		}
	}
	slices.Sort(out)
	return strings.Join(out, "; ")
}

func TestHelpdeskLoad(t *testing.T) {
	if os.Getenv("ANPFUEL_HELPDESK_LOAD") != "1" {
		t.Skip("set ANPFUEL_HELPDESK_LOAD=1 to run the load of the help reports")
	}
	settings := readLoadSettings(t)
	t.Logf("machine at the start: %s", machine())
	ownerDSN, owner := migratedDatabase(t, "helpdesk_load")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	bucket := loadBucket(t)
	ownerKey := admindomain.KeyPrefix + adminKeyEntropy(t)
	base, pid, stop := startLoadAPI(t, login.dsn(t, ownerDSN), append(helpdeskEnvironment(bucket, ownerKey),
		"ANPFUEL_HELPDESK_ENABLED=true", "GOMAXPROCS=2", "GOMEMLIMIT=768MiB")...)
	l := &loadRun{base: base, contract: newHelpdeskContract(t, base), client: &http.Client{Timeout: time.Minute,
		Transport: &http.Transport{MaxIdleConnsPerHost: 1024, IdleConnTimeout: 30 * time.Second}}}
	l.reset()
	checkFailures := func() {
		t.Helper()
		l.mu.Lock()
		defer l.mu.Unlock()
		if len(l.failures) > 0 {
			t.Fatalf("failures (first %d):\n%s", len(l.failures), strings.Join(l.failures, "\n"))
		}
	}

	var everyone []*loadPerson
	for index := range settings.actors {
		everyone = append(everyone, &loadPerson{ip: freshAddress(t), screen: index%4 == 3})
	}
	started := time.Now()
	people(everyone, 16, func(p *loadPerson) {
		name := make([]byte, 7)
		_, _ = rand.Read(name)
		created, ok := l.post("account", "/v1/accounts/keys", p.ip, map[string]any{"username": "ld" + hex.EncodeToString(name)}, 201)
		if ok {
			p.key = created["account_key"].(string)
			l.signIn(p)
		}
	})
	checkFailures()
	t.Logf("%d people signed in (a quarter on a computer) in %s", len(everyone), time.Since(started).Round(time.Millisecond))
	started = time.Now()
	seedHistory(t, owner, settings, everyone)
	var reports, messages, files, size int64
	if err := owner.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM helpdesk_reports),
		(SELECT count(*) FROM helpdesk_messages), (SELECT count(*) FROM helpdesk_files),
		pg_database_size(current_database())`).Scan(&reports, &messages, &files, &size); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded in %s: %d accounts, %d reports, %d messages, %d files; database %d MiB",
		time.Since(started).Round(time.Millisecond), settings.accounts+len(everyone), reports, messages, files, size>>20)
	// The statistics of the seeding reach the server before the baseline.
	time.Sleep(2 * time.Second)
	before, indexesBefore := helpdeskReads(t, owner), indexReads(t, owner)

	data := make([]byte, 1<<20)
	_, _ = rand.Read(data)
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	idle := processMemory(pid, "VmRSS")
	t.Logf("API resident memory before the load: %d MiB", idle>>20)
	var replies, uploads, parts int64
	turn := 0
	for _, level := range settings.levels {
		// An account session lasts fifteen minutes.
		people(everyone, 16, func(p *loadPerson) {
			if time.Since(p.signed) > loadAccessAge {
				l.signIn(p)
			}
		})
		checkFailures()
		l.reset()
		free := make(chan *loadPerson, len(everyone))
		for offset := range everyone {
			free <- everyone[(turn+offset)%len(everyone)]
		}
		actions := max(level*settings.rounds, settings.minimum)
		var next atomic.Int64
		var peak atomic.Int64
		done := make(chan struct{})
		var sampler sync.WaitGroup
		sampler.Go(func() {
			for {
				peak.Store(max(peak.Load(), processMemory(pid, "VmRSS")))
				select {
				case <-done:
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
		})
		var workers sync.WaitGroup
		started = time.Now()
		for range level {
			workers.Go(func() {
				for {
					n := int(next.Add(1)) - 1
					if n >= actions {
						return
					}
					p := <-free
					l.step(p, n, data, digest)
					free <- p
				}
			})
		}
		workers.Wait()
		took := time.Since(started)
		close(done)
		sampler.Wait()
		t.Log(l.report(level, actions, took, peak.Load()))
		checkFailures()
		turn += actions
	}
	replies, uploads, parts = l.replies.Load(), l.uploads.Load(), l.parts.Load()

	high := processMemory(pid, "VmHWM")
	t.Logf("API peak resident memory over the whole run: %d MiB (production limit %d MiB)", high>>20, loadMemoryLimit>>20)
	if high == 0 || high > loadMemoryLimit {
		t.Errorf("the API process reached %d MiB", high>>20)
	}
	// A stopped process has handed its statistics to the database.
	stop()
	time.Sleep(2 * time.Second)
	after := helpdeskReads(t, owner)
	for name, now := range after {
		whole, indexed := now.whole-before[name].whole, now.indexed-before[name].indexed
		t.Logf("%s under load: %d reads through an index, %d of the whole table", name, indexed, whole)
		// The other tables stay small enough for a plain scan to be right.
		large := slices.Contains([]string{"helpdesk_reports", "helpdesk_messages", "helpdesk_files", "helpdesk_web_sessions"}, name)
		if large && (whole > 0 || (indexed == 0 && name != "helpdesk_web_sessions")) {
			t.Errorf("%s: %d whole reads, %d indexed reads", name, whole, indexed)
		}
	}
	t.Logf("indexes under load: %s", indexUse(indexesBefore, indexReads(t, owner)))

	// Every accepted action is there exactly once, however often it was sent.
	var written, uploaded int64
	if err := owner.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM helpdesk_messages WHERE body = $1),
		(SELECT count(*) FROM helpdesk_files WHERE state = 'UPLOADED')`, loadReply).Scan(&written, &uploaded); err != nil {
		t.Fatal(err)
	}
	if written != replies || uploaded != uploads {
		t.Errorf("accepted %d replies and %d uploads, kept %d and %d", replies, uploads, written, uploaded)
	}
	t.Logf("accepted and kept: %d replies, %d uploads of %d parts", replies, uploads, parts)
	t.Logf("machine at the end: %s", machine())
}
