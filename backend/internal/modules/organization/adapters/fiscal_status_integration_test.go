//go:build integration

package adapters_test

import (
	"sync"
	"testing"
	"time"
)

// B-BR-FIS-193. Another client of the company confirms a committed write
// without sending it again. The previous client may already be revoked.
func TestFiscalOperationStatus(t *testing.T) { runFiscalBilling(t, "status") }

func (x splitFixture) testOperationStatus(t *testing.T) {
	t.Helper()
	type body = map[string]any
	const action = "operations/read"
	ask := func(c fiscalIntegration, id string, used int) body {
		t.Helper()
		v := c.check(t, c.sign(t, action, body{"operation_id": id}, 0), 200, "", used)
		at, err := time.Parse(time.RFC3339Nano, v["checked_at"].(string))
		if err != nil || time.Since(at).Abs() > time.Minute || v["operation_id"] != id {
			t.Fatal("status envelope", v, err)
		}
		return v
	}
	old := x.integration(t, "ledger.write")
	sale := body{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 900}
	id := sale["operation_id"].(string)
	if v := ask(old, id, 0); len(v) != 3 || v["state"] != "NOT_RECORDED" {
		t.Fatal("unknown operation", v)
	}
	old.check(t, old.sign(t, "entries/post", sale, 0), 200, "", 1)
	if v := ask(old, id, 1); len(v) != 6 || v["state"] != "RECORDED" || v["action"] != "entries/post" || v["same_client"] != true {
		t.Fatal("own operation", v)
	}
	x.revoke(t, old)
	old.check(t, old.sign(t, action, body{"operation_id": id}, 0), 401, "UNAUTHORIZED", 0)

	next := x.integration(t, "ledger.read")
	if v := ask(next, id, 1); v["state"] != "RECORDED" || v["same_client"] != false || v["recorded_at"] == nil {
		t.Fatal("previous client's operation", v)
	}
	// A grant without that area learns only that the identifier is taken.
	cash := x.integration(t, "cash.read", "schedule.read")
	if v := ask(cash, id, 1); len(v) != 3 || v["state"] != "USED_ELSEWHERE" {
		t.Fatal("told another area", v)
	}
	// The grant itself is an audited operation and no signed write.
	if v := ask(next, cash.id, 1); len(v) != 3 || v["state"] != "USED_ELSEWHERE" {
		t.Fatal("told an internal operation", v)
	}
	next.check(t, next.sign(t, action, body{"operation_id": "not-an-id"}, 0), 422, "VALIDATION_FAILED", 0)
	next.check(t, next.sign(t, action, body{"operation_id": id, "schema_version": 1}, 0), 400, "MALFORMED", 0)
	used := next.sign(t, action, body{"operation_id": id}, 0)
	again := next.sign(t, action, body{"operation_id": id}, 0)
	again.Header.Set("Authorization", used.Header.Get("Authorization"))
	next.check(t, used, 200, "", 1)
	next.check(t, again, 409, "CONFLICT", 0)

	// The status waits for a write in progress and never answers too early.
	writer := x.integration(t, "ledger.write")
	lock, err := x.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(t.Context()) }()
	pending := body{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 100}
	if _, err := lock.Exec(t.Context(), "LOCK TABLE org_fiscal_entries IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	blocked := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			var n int
			if err := x.f.Runtime.QueryRow(t.Context(), "SELECT count(*) FROM pg_locks WHERE NOT granted").Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n >= want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("nothing waited", n, want)
			}
		}
	}
	write, read := writer.sign(t, "entries/post", pending, 0), next.sign(t, action, body{"operation_id": pending["operation_id"]}, 0)
	var group sync.WaitGroup
	var writeCode int
	var answer body
	group.Go(func() { writeCode = writer.do(write).Code })
	blocked(1)
	group.Go(func() { answer = next.check(t, read, 200, "", 2) })
	blocked(2)
	if err := lock.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	group.Wait()
	if writeCode != 200 || answer["state"] != "RECORDED" {
		t.Fatal("answered before the write in progress", writeCode, answer)
	}

	// A full allowance must not hide a result. The free limit still holds,
	// exactly, when many readers arrive together.
	if _, err := x.f.Admin.Exec(t.Context(), "UPDATE org_fiscal_usage SET used=25000 WHERE org_id=$1", next.org); err != nil {
		t.Fatal(err)
	}
	if v := ask(next, id, 25000); v["state"] != "RECORDED" {
		t.Fatal("quota hid a recorded operation", v)
	}
	var free int
	const count = `SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1 AND client_id=$2 AND NOT charged`
	if err := x.f.Admin.QueryRow(t.Context(), count, next.org, next.id).Scan(&free); err != nil {
		t.Fatal(err)
	}
	if _, err := x.f.Admin.Exec(t.Context(), `INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged)
		SELECT org_id,client_id,gen_random_uuid(),term_start,action,NULL,false FROM org_fiscal_requests,generate_series(1,$3::integer)
		WHERE (org_id,client_id,request_id)=(SELECT org_id,client_id,request_id FROM org_fiscal_requests
		 WHERE org_id=$1 AND client_id=$2 LIMIT 1)`, next.org, next.id, 118-free); err != nil {
		t.Fatal(err)
	}
	codes := make([]int, 6)
	for i := range codes {
		r := next.sign(t, action, body{"operation_id": id}, 0)
		group.Go(func() { codes[i] = next.do(r).Code })
	}
	group.Wait()
	accepted, limited := 0, 0
	for _, code := range codes {
		switch code {
		case 200:
			accepted++
		case 429:
			limited++
		}
	}
	if err := x.f.Admin.QueryRow(t.Context(), count, next.org, next.id).Scan(&free); err != nil || accepted != 2 || limited != 4 || free != 120 {
		t.Fatal("free limit", accepted, limited, free, err)
	}
	next.check(t, next.sign(t, action, body{"operation_id": id}, 0), 429, "RATE_LIMITED", 0)
	var charged, entries int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1 AND charged),
		(SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1)`, next.org).Scan(&charged, &entries); err != nil || charged != 2 || entries != 2 {
		t.Fatal("a status read changed the journal", charged, entries, err)
	}
}
