//go:build integration

package adapters_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFiscalMachineCost(t *testing.T) { runFiscalBilling(t, "activity") }

// Observe the database calls, never SQL, arguments, identifiers or responses.
type fiscalCallCounter struct {
	queries, ledger            atomic.Int64
	proof, confirmation, owner atomic.Int64
}

func (c *fiscalCallCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	c.queries.Add(1)
	switch {
	case strings.HasPrefix(q.SQL, "-- name: FiscalClientProof "):
		c.proof.Add(1)
	case strings.HasPrefix(q.SQL, "-- name: ConfirmFiscalMandate "):
		c.confirmation.Add(1)
	case strings.HasPrefix(q.SQL, "-- name: FiscalOwnerMandate "):
		c.owner.Add(1)
	}
	for _, name := range []string{"FiscalBalance", "FiscalWatermark", "FiscalPost", "FiscalOriginal", "FiscalDraft"} {
		if strings.HasPrefix(q.SQL, "-- name: "+name+" ") {
			c.ledger.Add(1)
		}
	}
	return ctx
}
func (*fiscalCallCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *fiscalCallCounter) resetAdmission() {
	c.proof.Store(0)
	c.confirmation.Store(0)
	c.owner.Store(0)
}

// One key lookup before the authority locks and one confirmation after.
// Count only this decision, independently of subscription history lookups.
func (c *fiscalCallCounter) requireAdmission(t *testing.T) {
	t.Helper()
	if c.proof.Load() != 1 || c.confirmation.Load() != 1 || c.owner.Load() != 0 {
		t.Fatalf("unexpected signed admission work: proofs=%d confirmations=%d owner-only=%d", c.proof.Load(), c.confirmation.Load(), c.owner.Load())
	}
}

func (x splitFixture) measuredClient(t *testing.T, count *fiscalCallCounter) fiscalIntegration {
	t.Helper()
	cfg := x.f.Runtime.Config()
	cfg.ConnConfig.Tracer = count
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("open metering fixture")
	}
	t.Cleanup(pool.Close)
	x.router, _ = checkoutRouter(t, x, pool, fiscalCheckoutConfig(false))
	return x.integration(t, "ledger.write", "ledger.read")
}

func costPurchase(t *testing.T) map[string]any {
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "PURCHASE", "sku": "COST", "unit": "UN", "amount_centavos": 550, "quantity_milli": 2000}
}

func (x splitFixture) testFiscalActivity(t *testing.T) {
	t.Helper()
	var count fiscalCallCounter
	c := x.measuredClient(t, &count)
	type body = map[string]any
	const post = "entries/post"
	invoke := func(group, action string, v body, status int, code string, used int) int64 {
		t.Helper()
		r := c.sign(t, action, v, 0)
		count.queries.Store(0)
		count.ledger.Store(0)
		count.resetAdmission()
		c.check(t, r, status, code, used)
		count.requireAdmission(t)
		t.Logf("activity outcome=%s queries=%d ledger=%d", group, count.queries.Load(), count.ledger.Load())
		return count.ledger.Load()
	}
	// Inject a write failure in the projection after the journal callback.
	// Neither a successful operation nor a refusal may escape that failure.
	ctx := t.Context()
	if _, err := x.f.Admin.Exec(ctx, "ALTER TABLE org_fiscal_usage ADD CONSTRAINT fail_meter CHECK (false) NOT VALID"); err != nil {
		t.Fatal("install temporary meter fault")
	}
	original := costPurchase(t)
	c.check(t, c.sign(t, post, original, 0), 503, "UNAVAILABLE", 0)
	c.check(t, c.sign(t, "report/read", body{"month": "2026-13"}, 0), 503, "UNAVAILABLE", 0)
	var clean bool
	if err := x.f.Admin.QueryRow(ctx, `SELECT
	 NOT EXISTS (SELECT FROM org_fiscal_entries WHERE org_id=$1) AND
	 NOT EXISTS (SELECT FROM org_audit_events WHERE org_id=$1 AND operation_id=$2) AND
	 NOT EXISTS (SELECT FROM org_fiscal_requests WHERE org_id=$1) AND
	 NOT EXISTS (SELECT FROM org_fiscal_usage WHERE org_id=$1) AND
	 NOT EXISTS (SELECT FROM org_fiscal_attempts WHERE org_id=$1)`, c.org, original["operation_id"]).Scan(&clean); err != nil || !clean {
		t.Fatal("partially committed after meter failure")
	}
	if _, err := x.f.Admin.Exec(ctx, "ALTER TABLE org_fiscal_usage DROP CONSTRAINT fail_meter"); err != nil {
		t.Fatal("remove fixture fault")
	}
	if invoke("new", post, original, 200, "", 1) == 0 {
		t.Fatal("control failed to observe ledger")
	}
	// The successful request history survives pruning. A repeated proof
	// must remain a conflict without recording a second outcome.
	read, repeated := c.sign(t, "overview/read", body{}, 0), c.sign(t, "overview/read", body{}, 0)
	repeated.Header.Set("Authorization", read.Header.Get("Authorization"))
	count.queries.Store(0)
	count.ledger.Store(0)
	count.resetAdmission()
	c.check(t, read, 200, "", 2)
	count.requireAdmission(t)
	t.Logf("activity outcome=read queries=%d ledger=%d", count.queries.Load(), count.ledger.Load())
	expired, err := x.f.Admin.Exec(ctx, "UPDATE org_fiscal_attempts SET expires_at=statement_timestamp()-interval '1 second' WHERE org_id=$1", c.org)
	if err != nil || expired.RowsAffected() != 2 {
		t.Fatal("expire temporary attempts")
	}
	c.check(t, repeated, 409, "CONFLICT", 0)
	x.checkFiscalActivity(t, fiscalActivityCounts{used: 2})
	invoke("replay", post, original, 200, "", 2)
	invoke("retry", post, original, 200, "", 2)
	invoke("rate", post, original, 429, "RATE_LIMITED", 0)
	tag, err := x.f.Admin.Exec(t.Context(), "UPDATE org_fiscal_usage SET used=25000 WHERE org_id=$1", c.org)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("seed exhausted term")
	}
	invoke("full_read", "overview/read", body{}, 429, "QUOTA_EXCEEDED", 0)
	fresh := costPurchase(t)
	if invoke("full_write", post, fresh, 429, "QUOTA_EXCEEDED", 0) != 0 {
		t.Fatal("exhausted write reached ledger")
	}
	x.checkFiscalActivity(t, fiscalActivityCounts{used: 25000, replays: 2, quota: 2, limited: 1})
	var attempts, receipts, entries int
	if err := x.f.Admin.QueryRow(ctx, `SELECT
	 (SELECT count(*) FROM org_fiscal_attempts WHERE org_id=$1),
	 (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1),
	 (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1)`, c.org).Scan(&attempts, &receipts, &entries); err != nil || attempts != 5 || receipts != 4 || entries != 1 {
		t.Fatal("unexpected retained outcomes", attempts, receipts, entries)
	}
}

func TestFiscalMachineActivityUpgrade(t *testing.T) { runFiscalBilling(t, "activity_upgrade") }

func (x splitFixture) testFiscalActivityUpgrade(t *testing.T) {
	t.Helper()
	type body = map[string]any
	const list = "/fiscal/clients/list"
	v := x.call(t, x.owner, list, body{}, 200, "", "")
	org := x.scope.OrgID().String()
	// Simulate a paid meter from an older release without manufacturing
	// historical activity. Both routers will see the same last unit.
	tag, err := x.f.Admin.Exec(t.Context(), `INSERT INTO org_fiscal_usage(org_id,term_start,term_end,plan,used)
	 VALUES($1,$2,$3,'STARTER',24999)`, org, int64(v["term_start"].(float64)), int64(v["term_end"].(float64)))
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("legacy term setup")
	}
	view := x.valid(t, "EnterpriseFiscalClientList", x.call(t, x.owner, list, body{"include_activity": true}, 200, "", ""))
	a, ok := view["activity"].(body)
	if !ok || len(a) != 5 || view["used"] != float64(24999) {
		t.Fatal("lost legacy allowance")
	}
	for _, n := range a {
		if n != float64(0) {
			t.Fatal("invented pre-upgrade activity")
		}
	}

	first := x.integration(t, "ledger.read")
	second := x.integration(t, "ledger.read")
	second.router, _ = checkoutRouter(t, x, x.f.RuntimePool(t, 4), fiscalCheckoutConfig(false))
	const action = "overview/read"
	const contenders = 12
	var results [contenders]*httptest.ResponseRecorder
	start := make(chan struct{})
	var group sync.WaitGroup
	for i := range results {
		c := first
		if i%2 != 0 {
			c = second
		}
		r := c.sign(t, action, body{}, 0)
		group.Go(func() { <-start; results[i] = c.do(r) })
	}
	close(start)
	group.Wait()
	var won int
	for _, r := range results {
		if r.Code == 200 && r.Header().Get("X-Fiscal-Used") == "25000" {
			won++
			continue
		}
		if r.Code != 429 || strings.TrimSpace(r.Body.String()) != `{"code":"QUOTA_EXCEEDED"}` ||
			r.Header().Get("X-Fiscal-Used") != "25000" || r.Header().Get("Retry-After") == "" {
			t.Fatal("unexpected last-unit response", r.Code)
		}
	}
	if won != 1 {
		t.Fatal("last unit paid more or less than once", won)
	}
	x.checkFiscalActivity(t, fiscalActivityCounts{used: 25000, quota: contenders - 1})
	// Only the 8 KiB body may reserve a proof. It should stop before
	// cursor validation, while its oversize neighbor fails admission.
	for _, size := range []int{8192, 8193} {
		r := second.sign(t, action, body{"cursor": strings.Repeat("x", size-len(`{"cursor":""}`))}, 0)
		if r.ContentLength != int64(size) {
			t.Fatal("payload size")
		}
		if size == 8192 {
			second.check(t, r, 429, "QUOTA_EXCEEDED", 0)
		} else {
			second.check(t, r, 400, "MALFORMED", 0)
		}
	}
	x.checkFiscalActivity(t, fiscalActivityCounts{used: 25000, quota: contenders})
	var proofs, receipts int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT
	 (SELECT count(*) FROM org_fiscal_attempts WHERE org_id=$1),
	 (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1)`, org).Scan(&proofs, &receipts); err != nil || proofs != contenders+1 || receipts != 1 {
		t.Fatal("post-upgrade proof accounting", proofs, receipts)
	}
}
