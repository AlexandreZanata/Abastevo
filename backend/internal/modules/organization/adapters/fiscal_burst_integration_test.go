//go:build integration

package adapters_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFiscalSignedBurst(t *testing.T) {
	runFiscalBilling(t, "burst")
}

type burstResult struct {
	elapsed time.Duration
	code    int
	headers http.Header
	data    map[string]any
}

// Replay exactly one business operation, always with independent proofs.
// Only the local test server receives requests. Preserve the signed Host,
// path and payload and use the server's ephemeral TLS trust root.
func localBurst(client *http.Client, host string, r *http.Request) burstResult {
	r.RequestURI = ""
	r.URL.Host = host
	start := time.Now()
	resp, err := client.Do(r)
	if err != nil {
		return burstResult{}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	result := burstResult{elapsed: time.Since(start), code: resp.StatusCode, headers: resp.Header}
	if err != nil || resp.TLS == nil || json.Unmarshal(raw, &result.data) != nil {
		return burstResult{}
	}
	return result
}

func (r burstResult) usage(t *testing.T) int {
	t.Helper()
	n, e := strconv.Atoi(r.headers.Get("X-Fiscal-Used"))
	if r.code != 200 || e != nil || n < 1 || r.headers.Get("X-Fiscal-Term-End") == "" || r.headers.Get("X-Fiscal-Limit") != "25000" ||
		r.headers.Get("Cache-Control") != "private, no-store" || r.data["billing"] != nil {
		t.Fatal("bad local TLS or metering result", r.code)
	}
	return n
}

func (r burstResult) overview(t *testing.T, expected map[string]bool, current string) {
	t.Helper()
	rows, ok := r.data["entries"].([]any)
	if !ok || len(r.data) != 5 || r.data["more"] != false || r.data["next_cursor"] != "" {
		t.Fatal("incomplete signed overview", r.code)
	}
	seen := map[string]bool{}
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		id, _ := row["operation_id"].(string)
		if !expected[id] || seen[id] || row["kind"] != "SERVICE" || row["revenue_centavos"] != float64(1212) {
			t.Fatal("unexpected, duplicate or foreign entry")
		}
		seen[id] = true
	}
	for id := range expected {
		if id != current && !seen[id] {
			t.Fatal("lost prior service")
		}
	}
}

func checkBurstTotals(t *testing.T, x splitFixture, entries, receipts, attempts int) {
	t.Helper()
	x.clients(t, 24, true)
	var rows, total, accepted, charged, proofs int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT
 (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1),
 (SELECT coalesce(sum(revenue),0) FROM org_fiscal_entries WHERE org_id=$1),
 (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1),
 (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1 AND charged),
 (SELECT count(*) FROM org_fiscal_attempts WHERE org_id=$1)`, x.scope.OrgID().String()).Scan(&rows, &total, &accepted, &charged, &proofs); err != nil || rows != entries || total != 1212*entries || accepted != receipts || charged != 24 || proofs != attempts {
		t.Fatal("journal, receipts or proof counts do not reconcile", rows, total, accepted, charged, proofs)
	}
}

func runFiscalBurst(t *testing.T, x, other splitFixture, pool *pgxpool.Pool) {
	t.Helper()
	writer := x.integration(t, "ledger.write")
	a := x.integration(t, "ledger.read")
	b := other.integration(t, "ledger.read")
	x.checkFiscalActivity(t, fiscalActivityCounts{})
	other.checkFiscalActivity(t, fiscalActivityCounts{})
	server := httptest.NewTLSServer(x.router)
	defer server.Close()
	client := server.Client()
	client.Timeout = 15 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	transport := client.Transport.(*http.Transport)
	transport.Proxy = nil
	transport.MaxIdleConnsPerHost = 8
	host := server.Listener.Addr().String()
	stats := map[string][]time.Duration{}
	record := func(key string, r burstResult) { stats[key] = append(stats[key], r.elapsed) }
	read := func(c fiscalIntegration) *http.Request { return c.sign(t, "overview/read", map[string]any{}, 0) }
	before := pool.Stat()
	start := time.Now()
	for i := range 12 {
		r := localBurst(client, host, read(b))
		if r.usage(t) != i+1 {
			t.Fatal("control usage")
		}
		r.overview(t, nil, "")
		record("control", r)
	}
	active := time.Now()
	ids := map[string]bool{}
	for wave := range 12 {
		id := onboardingID(t)
		ids[id] = true
		sale := map[string]any{"schema_version": 1, "operation_id": id, "kind": "SERVICE", "amount_centavos": 1212}
		reqs := [6]*http.Request{read(a), read(b)}
		for n := 2; n < len(reqs); n++ {
			reqs[n] = writer.sign(t, "entries/post", sale, 0)
		}
		var results [6]burstResult
		gate := make(chan struct{})
		var wg sync.WaitGroup
		for j, req := range reqs {
			wg.Go(func() { <-gate; results[j] = localBurst(client, host, req) })
		}
		close(gate)
		wg.Wait()
		ar, br := results[0], results[1]
		n := ar.usage(t)
		if n < 2*wave+1 || n > 2*wave+2 || br.usage(t) != 13+wave {
			t.Fatal("cross-company meter mismatch")
		}
		ar.overview(t, ids, id)
		br.overview(t, nil, "")
		record("active_read", ar)
		record("isolated_read", br)
		created, replayed, limited := 0, 0, 0
		for _, r := range results[2:] {
			if r.code == 429 {
				if len(r.data) != 1 || r.data["code"] != "RATE_LIMITED" || r.headers.Get("Retry-After") != "60" ||
					r.headers.Get("Cache-Control") != "private, no-store" || r.headers.Get("X-Fiscal-Used") != "" || r.headers.Get("X-Fiscal-Limit") != "" || r.headers.Get("X-Fiscal-Term-End") != "" {
					t.Fatal("refusal disclosed private state or used incorrect backoff")
				}
				limited++
				record("refusal", r)
				continue
			}
			used := r.usage(t)
			replay, ok := r.data["replayed"].(bool)
			if !ok || len(r.data) != 2 || r.data["operation_id"] != id || used < 2*wave+1 || used > 2*wave+2 {
				t.Fatal("invalid posting receipt")
			}
			if replay {
				replayed++
				record("replay", r)
			} else {
				if used == n {
					t.Fatal("posting and read consumed same unit")
				}
				created++
				record("original", r)
			}
		}
		if created != 1 || replayed != 2 || limited != 1 {
			t.Fatal("wrong receipt distribution", created, replayed, limited)
		}
	}
	end := time.Now()
	after := pool.Stat()
	checkBurstTotals(t, x, 12, 48, 60)
	checkBurstTotals(t, other, 0, 24, 24)
	// Outside the timed waves, compare the owner's billing view against
	// both independent sets of committed admissions, including refusals.
	x.checkFiscalActivity(t, fiscalActivityCounts{used: 24, replays: 24, limited: 12})
	other.checkFiscalActivity(t, fiscalActivityCounts{used: 24})
	t.Logf("burst total_ms=%d concurrent_ms=%d pool_acquires=%d empty_acquires=%d pool_acquire_us=%d", end.Sub(start).Milliseconds(), end.Sub(active).Milliseconds(), after.AcquireCount()-before.AcquireCount(), after.EmptyAcquireCount()-before.EmptyAcquireCount(), (after.AcquireDuration() - before.AcquireDuration()).Microseconds())
	for _, key := range []string{"control", "isolated_read", "active_read", "original", "replay", "refusal"} {
		s := stats[key]
		slices.Sort(s)
		q := func(p int) int64 { return s[(len(s)*p+99)/100-1].Microseconds() }
		t.Logf("burst group=%s calls=%d p50_us=%d p95_us=%d max_us=%d", key, len(s), q(50), q(95), q(100))
	}
}
