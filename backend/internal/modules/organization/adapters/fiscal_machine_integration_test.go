//go:build integration

package adapters_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFiscalMachineClients(t *testing.T) { runFiscalBilling(t, "machine") }

func TestFiscalMachineReadQuota(t *testing.T) { runFiscalBilling(t, "read_quota") }

type fiscalIntegration struct {
	id, org string
	key     ed25519.PrivateKey
	router  http.Handler
}

func (x splitFixture) integration(t *testing.T, scopes ...string) fiscalIntegration {
	t.Helper()
	key, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := fiscalIntegration{onboardingID(t), x.scope.OrgID().String(), secret, x.router}
	body := map[string]any{"schema_version": 1, "operation_id": c.id, "days": 90, "public_key": "ed25519:" + base64.RawURLEncoding.EncodeToString(key), "scopes": scopes}
	const grant = "/fiscal/clients/grant"
	x.call(t, x.finance, grant, body, 403, "FORBIDDEN", "subs.plan.manage")
	if x.call(t, x.owner, grant, body, 200, "", "")["replayed"] != false || x.call(t, x.owner, grant, body, 200, "", "")["replayed"] != true {
		t.Fatal("grant receipt")
	}
	body["days"] = 89
	x.call(t, x.owner, grant, body, 409, "OPERATION_ID_REUSED", "")
	body["operation_id"] = onboardingID(t)
	x.call(t, x.owner, grant, body, 409, "CONFLICT", "")
	body["days"] = 91
	x.call(t, x.owner, grant, body, 422, "VALIDATION_FAILED", "")
	body["revision"] = nil
	x.call(t, x.owner, grant, body, 400, "MALFORMED", "")
	return c
}

// Construct the wire message independently from the product client.
func (c fiscalIntegration) sign(t *testing.T, action string, value any, skew int64) *http.Request {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("encode")
	}
	path := "/v1/fiscal/organizations/" + c.org + "/" + action
	stamp := time.Now().Unix() + skew
	nonce := onboardingID(t)
	prefix := fmt.Sprintf("abastevo-fiscal-v1\n%s\n%d\n%s\nPOST\n%s\n%s\n", c.id, stamp, nonce, deviceTestOrigin, path)
	sig := ed25519.Sign(c.key, append([]byte(prefix), raw...))
	r := httptest.NewRequest("POST", deviceTestOrigin+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", fmt.Sprintf("Fiscal-Ed25519 %s.%d.%s.%s", c.id, stamp, nonce, base64.RawURLEncoding.EncodeToString(sig)))
	return r
}

func (c fiscalIntegration) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c.router.ServeHTTP(w, r)
	return w
}

func (c fiscalIntegration) check(t *testing.T, r *http.Request, want int, code string, used int) map[string]any {
	t.Helper()
	w := c.do(r)
	var v map[string]any
	if w.Code != want || w.Header().Get("Cache-Control") != "private, no-store" || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatalf("machine response %d expected %d", w.Code, want)
	}
	if want != 200 {
		if len(v) != 1 || v["code"] != code || w.Header().Get("X-Fiscal-Used") != "" ||
			w.Header().Get("X-Fiscal-Limit") != "" || w.Header().Get("X-Fiscal-Term-End") != "" ||
			(code == "RATE_LIMITED") != (w.Header().Get("Retry-After") == "60") {
			t.Fatal("error contract", v["code"], code)
		}
	} else if w.Header().Get("X-Fiscal-Limit") != "25000" || w.Header().Get("X-Fiscal-Used") != strconv.Itoa(used) || w.Header().Get("X-Fiscal-Term-End") == "" || v["billing"] != nil {
		t.Fatal("incorrect usage or exposed billing", w.Header().Get("X-Fiscal-Used"), used)
	}
	return v
}

func (x splitFixture) clients(t *testing.T, used int, enabled bool) []any {
	t.Helper()
	v := x.valid(t, "EnterpriseFiscalClientList", x.call(t, x.owner, "/fiscal/clients/list", map[string]any{}, 200, "", ""))
	if v["used"] != float64(used) || v["enabled"] != enabled {
		t.Fatal("portal usage mismatch", v["used"], used)
	}
	return v["clients"].([]any)
}

func (x splitFixture) revoke(t *testing.T, c fiscalIntegration) {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "client_id": c.id}
	for _, replay := range []bool{false, true} {
		if x.call(t, x.owner, "/fiscal/clients/revoke", body, 200, "", "")["replayed"] != replay {
			t.Fatal("revocation receipt")
		}
	}
	c.check(t, c.sign(t, "overview/read", map[string]any{}, 0), 401, "UNAUTHORIZED", 0)
}

func (x splitFixture) testMachine(t *testing.T) func() {
	t.Helper()
	type body = map[string]any
	c := x.integration(t, "ledger.read", "ledger.write", "cash.read", "cash.write", "schedule.read", "schedule.write")
	reader := x.integration(t, "ledger.read")
	if len(x.clients(t, 0, true)) != 2 {
		t.Fatal("client count")
	}
	const read = "overview/read"
	const post = "entries/post"
	for _, skew := range []int64{-90, 90} {
		c.check(t, c.sign(t, read, body{}, skew), 401, "UNAUTHORIZED", 0)
	}
	other := c
	other.org = onboardingID(t)
	other.check(t, other.sign(t, read, body{}, 0), 401, "UNAUTHORIZED", 0)
	other = c
	other.key = reader.key
	c.check(t, other.sign(t, read, body{}, 0), 401, "UNAUTHORIZED", 0)
	for _, header := range []string{"Cookie", "Origin", "Content-Encoding", "Content-Type", "Authorization"} {
		r := c.sign(t, read, body{}, 0)
		r.Header.Add(header, "synthetic")
		if header == "Authorization" {
			c.check(t, r, 401, "UNAUTHORIZED", 0)
		} else {
			c.check(t, r, 400, "MALFORMED", 0)
		}
	}
	query := c.sign(t, read, body{}, 0)
	query.URL.ForceQuery = true
	c.check(t, query, 400, "MALFORMED", 0)
	tampered := c.sign(t, read, body{"cursor": ""}, 0)
	tampered.Header.Set("Authorization", c.sign(t, read, body{}, 0).Header.Get("Authorization"))
	c.check(t, tampered, 401, "UNAUTHORIZED", 0)
	for _, bad := range []body{{"cursor": nil}, {"cursor": "foreign"}, {"family_id": ""}, {"CURSOR": ""}, {"extra": strings.Repeat("x", 8192)}} {
		c.check(t, c.sign(t, read, bad, 0), 400, "MALFORMED", 0)
	}
	invalid := c.sign(t, "report/read", body{"month": "2026-13"}, 0)
	invalidAgain := c.sign(t, "report/read", body{"month": "2026-13"}, 0)
	invalidAgain.Header.Set("Authorization", invalid.Header.Get("Authorization"))
	c.check(t, invalid, 422, "VALIDATION_FAILED", 0)
	c.check(t, invalidAgain, 409, "CONFLICT", 0)
	reader.check(t, reader.sign(t, "cash/read", body{"month": "2026-01"}, 0), 403, "FORBIDDEN", 0)
	command := func() body {
		return body{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 1212}
	}
	sale := command()
	plan := body{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": sale["operation_id"], "revision": 2, "schedule_revision": 0, "installments": []body{{"due_date": "2030-01-01", "amount_centavos": 712}, {"due_date": "2030-02-01", "amount_centavos": 500}}}
	terms := body{"entry_id": sale["operation_id"]}
	forecast := body{"period": "2030-02"}
	legacy := x.integration(t, "ledger.read", "ledger.write", "cash.read", "cash.write")
	calendar := x.integration(t, "schedule.read")
	calendar.check(t, calendar.sign(t, "cash/read", body{"month": "2030-02"}, 0), 403, "FORBIDDEN", 0)
	calendar.check(t, calendar.sign(t, "cash/schedule", plan, 0), 403, "FORBIDDEN", 0)
	for op, input := range map[string]body{"cash/terms": terms, "cash/schedule": plan, "cash/agenda": forecast} {
		reader.check(t, reader.sign(t, op, input, 0), 403, "FORBIDDEN", 0)
		legacy.check(t, legacy.sign(t, op, input, 0), 403, "FORBIDDEN", 0)
	}
	x.revoke(t, legacy)
	x.revoke(t, calendar)
	malformed := maps.Clone(plan)
	malformed["installments"] = []body{{"DUE_DATE": "2030-02-01", "amount_centavos": 1212}}
	c.check(t, c.sign(t, "cash/schedule", malformed, 0), 400, "MALFORMED", 0)
	reader.check(t, reader.sign(t, post, sale, 0), 403, "FORBIDDEN", 0)
	bad := maps.Clone(sale)
	bad["access_token"] = ""
	c.check(t, c.sign(t, post, bad, 0), 400, "MALFORMED", 0)
	x.clients(t, 0, true)
	retry := c.sign(t, post, sale, 0)
	first := c.sign(t, post, sale, 0)
	retry.Header.Set("Authorization", first.Header.Get("Authorization"))
	if c.check(t, first, 200, "", 1)["replayed"] != false {
		t.Fatal("missing new sale")
	}
	c.check(t, retry, 409, "CONFLICT", 0)
	if c.check(t, c.sign(t, post, sale, 0), 200, "", 1)["replayed"] != true {
		t.Fatal("missing replay")
	}
	bad = maps.Clone(sale)
	bad["amount_centavos"] = 1213
	c.check(t, c.sign(t, post, bad, 0), 409, "OPERATION_ID_REUSED", 0)
	x.call(t, x.owner, "/fiscal/"+post, sale, 409, "OPERATION_ID_REUSED", "")
	draft := body{"schema_version": 1, "operation_id": onboardingID(t), "sale_id": sale["operation_id"], "model": "NFSE"}
	c.check(t, c.sign(t, "drafts/create", draft, 0), 200, "", 2)
	cash := body{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SETTLE", "amount_centavos": 712, "entry_id": sale["operation_id"], "revision": 1, "reference": "SYNTHETIC-API-01", "method": "PIX"}
	c.check(t, c.sign(t, "cash/record", cash, 0), 200, "", 3)
	hist := c.check(t, c.sign(t, "cash/history", body{"entry_id": sale["operation_id"]}, 0), 200, "", 4)
	if hist["item"].(body)["paid_centavos"] != float64(712) {
		t.Fatal("payment lost")
	}
	month := body{"month": time.Now().UTC().Format("2006-01")}
	c.check(t, c.sign(t, "cash/read", month, 0), 200, "", 5)
	c.check(t, c.sign(t, "report/read", month, 0), 200, "", 6)
	reader.check(t, reader.sign(t, read, body{}, 0), 200, "", 7)
	for _, again := range []bool{false, true} {
		if c.check(t, c.sign(t, "cash/schedule", plan, 0), 200, "", 8)["replayed"] != again {
			t.Fatal("schedule replay or meter")
		}
	}
	if r := c.check(t, c.sign(t, "cash/terms", terms, 0), 200, "", 9); r["schedule_revision"] != float64(1) || len(r["installments"].([]any)) != 2 {
		t.Fatal("missing terms")
	}
	if r := c.check(t, c.sign(t, "cash/agenda", forecast, 0), 200, "", 10); r["receivable_centavos"] != "500" || len(r["items"].([]any)) != 1 {
		t.Fatal("missing forecast")
	}
	compete := func(a, b *http.Request, want int) {
		t.Helper()
		var group sync.WaitGroup
		statuses := make([]int, 2)
		for i, r := range []*http.Request{a, b} {
			group.Go(func() { statuses[i] = c.do(r).Code })
		}
		group.Wait()
		slices.Sort(statuses)
		if statuses[0] != 200 || statuses[1] != want {
			t.Fatal("race", statuses, want)
		}
	}
	r1, r2 := c.sign(t, read, body{}, 0), c.sign(t, read, body{}, 0)
	r2.Header.Set("Authorization", r1.Header.Get("Authorization"))
	compete(r1, r2, 409)
	x.clients(t, 11, true)
	var n int
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1 AND charged", c.org).Scan(&n); err != nil || n != 11 {
		t.Fatal("charge reconciliation", n, err)
	}
	x.revoke(t, reader)
	if len(x.clients(t, 11, true)) != 1 {
		t.Fatal("revoked client visible")
	}
	// Seed only the disposable term counter. The losing request must not
	// leave a purchase, audit receipt, stock change or usage receipt.
	tag, err := x.f.Admin.Exec(t.Context(), "UPDATE org_fiscal_usage SET used=24999 WHERE org_id=$1", c.org)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(err)
	}
	purchase := func() body {
		return body{"schema_version": 1, "operation_id": onboardingID(t), "kind": "PURCHASE", "sku": "RACE", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 501}
	}
	a, b := purchase(), purchase()
	compete(c.sign(t, post, a, 0), c.sign(t, post, b, 0), 429)
	for _, table := range []string{"org_fiscal_entries", "org_audit_events", "org_fiscal_requests"} {
		if err := x.f.Admin.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" WHERE org_id=$1 AND operation_id IN ($2,$3)", c.org, a["operation_id"], b["operation_id"]).Scan(&n); err != nil || n != 1 {
			t.Fatal("uncommitted charge leaked", table, n, err)
		}
	}
	c.check(t, c.sign(t, read, body{}, 0), 429, "QUOTA_EXCEEDED", 0)
	c.check(t, c.sign(t, post, sale, 0), 200, "", 25000)
	x.clients(t, 25000, true)
	// The first recovery response may also be lost. Two concurrent
	// attempts at a second recovery compete for one remaining receipt.
	const create = "drafts/create"
	c.check(t, c.sign(t, create, draft, 0), 200, "", 25000)
	compete(c.sign(t, create, draft, 0), c.sign(t, create, draft, 0), 429)
	limited, repeated := c.sign(t, create, draft, 0), c.sign(t, create, draft, 0)
	repeated.Header.Set("Authorization", limited.Header.Get("Authorization"))
	c.check(t, limited, 429, "RATE_LIMITED", 0)
	c.check(t, repeated, 409, "CONFLICT", 0)
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_fiscal_requests
 WHERE org_id=$1 AND operation_id=$2 AND NOT charged`, c.org, draft["operation_id"]).Scan(&n); err != nil || n != 2 {
		t.Fatal("recovery receipt count", n, err)
	}
	changed := maps.Clone(draft)
	changed["sale_id"] = onboardingID(t)
	c.check(t, c.sign(t, create, changed, 0), 409, "OPERATION_ID_REUSED", 0)
	// A different operation can still be recovered at full paid quota.
	c.check(t, c.sign(t, "cash/record", cash, 0), 200, "", 25000)
	x.clients(t, 25000, true)
	// Protect retries from unbounded receipt growth without spending a unit.
	// Seed 120 fresh receipts instead of relying on the rate of the test host.
	_, err = x.f.Admin.Exec(t.Context(), `INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged)
 SELECT org_id,$2,gen_random_uuid(),term_start,'entries/post',$3,false FROM org_fiscal_usage CROSS JOIN generate_series(1,120)
 WHERE org_id=$1`, c.org, c.id, sale["operation_id"])
	if err != nil {
		t.Fatal("seed replays", err)
	}
	c.check(t, c.sign(t, post, sale, 0), 429, "RATE_LIMITED", 0)
	// Only one replay of this payment exists. The client cap must still
	// apply even though its own operation window has room.
	c.check(t, c.sign(t, "cash/record", cash, 0), 429, "RATE_LIMITED", 0)
	expired := x.integration(t, "ledger.read")
	tag, err = x.f.Admin.Exec(t.Context(), `UPDATE org_fiscal_clients SET created_at=statement_timestamp()-interval '48 hours',
 expires_at=statement_timestamp()-interval '1 hour' WHERE org_id=$1 AND client_id=$2`, expired.org, expired.id)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("expire client", err)
	}
	expired.check(t, expired.sign(t, read, body{}, 0), 401, "UNAUTHORIZED", 0)
	if len(x.clients(t, 25000, true)) != 1 {
		t.Fatal("expired grant visible")
	}
	return func() {
		c.check(t, c.sign(t, read, body{}, 0), 403, "FORBIDDEN", 0)
		x.clients(t, 0, false)
		x.revoke(t, c)
		if len(x.clients(t, 0, false)) != 0 {
			t.Fatal("revocation after refund")
		}
	}
}

func (x splitFixture) testReadQuota(t *testing.T) {
	t.Helper()
	type body = map[string]any
	c := x.integration(t, "schedule.read")
	peer := x.integration(t, "ledger.read")
	month := body{"month": "2026-01"}
	peer.check(t, peer.sign(t, "report/read", month, 0), 200, "", 1)
	tag, err := x.f.Admin.Exec(t.Context(), "UPDATE org_fiscal_usage SET used=24999 WHERE org_id=$1", c.org)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("seed final unit", err)
	}
	// Both clients may see one remaining unit. The final atomic charge
	// must still allow exactly one success across the whole organization.
	const agenda = "cash/agenda"
	filter := body{"period": "2026-01"}
	left, right := c.sign(t, agenda, filter, 0), peer.sign(t, "report/read", month, 0)
	var a, b *httptest.ResponseRecorder
	var race sync.WaitGroup
	race.Go(func() { a = c.do(left) })
	race.Go(func() { b = peer.do(right) })
	race.Wait()
	if a.Code != 200 {
		a, b = b, a
	}
	if a.Code != 200 || a.Header().Get("X-Fiscal-Used") != "25000" || b.Code != 429 || strings.TrimSpace(b.Body.String()) != `{"code":"QUOTA_EXCEEDED"}` {
		t.Fatal("last read was not atomic", a.Code, b.Code)
	}
	// An invalid period would fail business validation if the callback
	// ran. Full quota stops both that path and valid aggregate reads.
	bad := body{"period": "2026-13"}
	fast, duplicate := c.sign(t, agenda, bad, 0), c.sign(t, agenda, bad, 0)
	duplicate.Header.Set("Authorization", fast.Header.Get("Authorization"))
	c.check(t, fast, 429, "QUOTA_EXCEEDED", 0)
	c.check(t, duplicate, 409, "CONFLICT", 0)
	c.check(t, c.sign(t, agenda, filter, 0), 429, "QUOTA_EXCEEDED", 0)
	peer.check(t, peer.sign(t, agenda, filter, 0), 403, "FORBIDDEN", 0)
	x.clients(t, 25000, true)
	var n int
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1", c.org).Scan(&n); err != nil || n != 2 {
		t.Fatal("refusal created a durable receipt", n, err)
	}
}

func TestFiscalMachineRenewalAndOwnership(t *testing.T) { runFiscalBilling(t, "renewal") }

func (x splitFixture) testRenewal(t *testing.T, advance func()) {
	t.Helper()
	c := x.integration(t, "ledger.read", "ledger.write")
	sale := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 400}
	c.check(t, c.sign(t, "entries/post", sale, 0), 200, "", 1)
	advance()
	x.clients(t, 0, true)
	if c.check(t, c.sign(t, "entries/post", sale, 0), 200, "", 0)["replayed"] != true {
		t.Fatal("lost a paid prior term receipt")
	}
	const read = "overview/read"
	c.check(t, c.sign(t, read, struct{}{}, 0), 200, "", 1)
	var terms, charged int
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT count(*),sum(used) FROM org_fiscal_usage WHERE org_id=$1", c.org).Scan(&terms, &charged); err != nil || terms != 2 || charged != 2 {
		t.Fatal("renewal usage", terms, charged, err)
	}
	// A later reappointment of the same account must not reactivate the
	// original grant. The current owner may still close it.
	matrixAssign(t, x.deviceFixtureState, x.owner, "ADMIN", "ORG", "ACTIVE")
	c.check(t, c.sign(t, read, struct{}{}, 0), 403, "FORBIDDEN", 0)
	matrixAssign(t, x.deviceFixtureState, x.owner, "OWNER", "ORG", "ACTIVE")
	c.check(t, c.sign(t, read, struct{}{}, 0), 403, "FORBIDDEN", 0)
	x.clients(t, 1, true)
	x.revoke(t, c)
}
