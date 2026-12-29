//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// B-BR-FIS-192. Saturate the journal of one company with reads that cannot
// finish, then observe everybody else through the same routes and pool.
func TestFiscalReadSaturation(t *testing.T) { runFiscalBilling(t, "read_slots") }

func (x splitFixture) testReadSlots(t *testing.T) {
	t.Helper()
	type body = map[string]any
	month := body{"month": "2026-01"}
	reader := x.integration(t, "schedule.read", "ledger.read")
	writer := x.integration(t, "ledger.write")
	agenda := body{"period": "2026-01"}
	reader.check(t, reader.sign(t, "cash/agenda", agenda, 0), 200, "", 1)
	since := x.checkFiscalActivity(t, fiscalActivityCounts{used: 1})

	lock, err := x.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(t.Context()) }()
	if _, err := lock.Exec(t.Context(), "LOCK TABLE org_fiscal_schedules IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		*httptest.ResponseRecorder
		elapsed time.Duration
	}
	timed := func(r *http.Request) answer {
		start := time.Now()
		return answer{reader.do(r), time.Since(start)}
	}
	stuck := make([]answer, 2)
	requests := []*http.Request{reader.sign(t, "cash/agenda", agenda, 0), reader.sign(t, "cash/agenda", agenda, 0)}
	var group sync.WaitGroup
	for i, r := range requests {
		group.Go(func() { stuck[i] = timed(r) })
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var blocked int
		if err := x.f.Runtime.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks
			WHERE relation='org_fiscal_schedules'::regclass AND NOT granted`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the two reads did not reach the journal", blocked)
		}
	}
	// A third journal read of this company, on a table that nobody holds.
	refused := reader.sign(t, "report/read", month, 0)
	again := refused.Clone(t.Context())
	raw, _ := json.Marshal(month)
	again.Body = io.NopCloser(bytes.NewReader(raw))
	third := timed(refused)
	if third.Code != 429 || strings.TrimSpace(third.Body.String()) != `{"code":"RATE_LIMITED"}` || third.Header().Get("Retry-After") != "2" ||
		third.elapsed < 400*time.Millisecond || third.elapsed > 1500*time.Millisecond {
		t.Fatal("third journal read", third.Code, third.elapsed, third.Header().Get("Retry-After"))
	}
	// An exact lookup takes no slot and keeps answering for the same company.
	start := time.Now()
	reader.check(t, reader.sign(t, "stock/read", body{"sku": "NONE"}, 0), 404, "NOT_FOUND", 0)
	if waited := time.Since(start); waited > 1500*time.Millisecond {
		t.Fatal("light traffic queued behind journal reads", waited)
	}
	group.Wait()
	for _, r := range stuck {
		if r.Code != 503 || strings.TrimSpace(r.Body.String()) != `{"code":"UNAVAILABLE"}` || r.elapsed < 3500*time.Millisecond || r.elapsed > 7*time.Second {
			t.Fatal("statement limit", r.Code, r.elapsed)
		}
	}
	if err := lock.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The refused proof was neither charged nor spent. The same bytes work now.
	reader.check(t, again, 200, "", 2)
	sale := body{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 100}
	writer.check(t, writer.sign(t, "entries/post", sale, 0), 200, "", 3)
	if x.checkFiscalActivity(t, fiscalActivityCounts{used: 3, other: 3}) != since {
		t.Fatal("saturation moved the observation start")
	}
	x.call(t, x.finance, "/fiscal/cash/read", month, 200, "", "")
}
