//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// B-BR-FIS-036. Only explicitly reviewed observations can become matches.
// A comparison is private and read-only. A batch is a single audited write.
const (
	fiscalCashCompare   = "/fiscal/cash/compare"
	fiscalCashReconcile = "/fiscal/cash/reconcile"
)

type statementBody = map[string]any

func statementEntry(t *testing.T, x splitFixture, kind string, amount int64) string {
	t.Helper()
	id := onboardingID(t)
	x.call(t, x.owner, fiscalPost, statementBody{"schema_version": 1, "operation_id": id, "kind": kind, "amount_centavos": amount}, 200, "", "")
	return id
}

func statementFlow(t *testing.T, x splitFixture, entry, kind, direction, ref string, amount int64, revision int) statementBody {
	t.Helper()
	id := onboardingID(t)
	x.call(t, x.owner, fiscalCashRecord, statementBody{
		"schema_version": 1, "operation_id": id, "entry_id": entry, "revision": revision,
		"kind": kind, "method": "PIX", "reference": ref, "amount_centavos": amount,
	}, 200, "", "")
	return statementBody{"entry_id": entry, "original_id": id, "revision": revision + 1,
		"reference": ref, "amount_centavos": amount, "direction": direction}
}

func statementWith(line statementBody, field string, value any) statementBody {
	copy := maps.Clone(line)
	copy[field] = value
	return copy
}

func statementReview(lines ...statementBody) statementBody {
	selected := make([]statementBody, len(lines))
	for i, l := range lines {
		selected[i] = statementBody{"reference": l["reference"], "direction": l["direction"], "amount_centavos": l["amount_centavos"]}
	}
	return statementBody{"lines": selected}
}

func statementBatch(t *testing.T, lines ...statementBody) statementBody {
	t.Helper()
	return statementBody{"schema_version": 1, "operation_id": onboardingID(t), "lines": lines}
}

var privateStatementField = regexp.MustCompile(`SYNTHETIC-|[[:xdigit:]]{64}|reference|digest`)

func checkStatementPrivacy(t *testing.T, body statementBody) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil || privateStatementField.Match(raw) {
		t.Fatal("statement response disclosed a private reference or digest")
	}
}

func statementHistory(t *testing.T, x splitFixture, line statementBody) statementBody {
	t.Helper()
	h := x.call(t, x.owner, fiscalCashHistory, statementBody{"entry_id": line["entry_id"]}, 200, "", "")
	checkStatementPrivacy(t, h)
	return x.valid(t, "EnterpriseFiscalCashHistory", h)
}

// Compare ready observations against the history contract, including the
// current revision, rather than just checking that an ID was returned.
func statementReady(t *testing.T, x splitFixture, line statementBody) statementBody {
	t.Helper()
	h := statementHistory(t, x, line)
	for _, v := range h["events"].([]any) {
		event := v.(statementBody)
		if event["operation_id"] == line["original_id"] && event["matched"] == false && event["reversed"] == false {
			return statementBody{"status": "READY", "item": h["item"], "event": event}
		}
	}
	t.Fatal("expected active original flow")
	return nil
}

func statementSnapshot(t *testing.T, x splitFixture) string {
	t.Helper()
	var state string
	err := x.f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array(
		(SELECT jsonb_agg(to_jsonb(c) ORDER BY operation_id) FROM org_fiscal_cash c WHERE org_id=$1),
		(SELECT jsonb_agg(to_jsonb(a) ORDER BY operation_id) FROM org_audit_events a WHERE org_id=$1 AND action LIKE 'fiscal.%'),
		(SELECT jsonb_agg(to_jsonb(e) ORDER BY operation_id) FROM org_fiscal_entries e WHERE org_id=$1)
	)::text`, x.scope.OrgID().String()).Scan(&state)
	if err != nil || strings.Contains(state, "SYNTHETIC-") {
		t.Fatal("cannot verify statement journal without exposing raw references")
	}
	return state
}

func statementReceipt(t *testing.T, x splitFixture, actor matrixPerson, batch statementBody, replayed bool) {
	t.Helper()
	v := x.call(t, actor, fiscalCashReconcile, batch, 200, "", "")
	if !reflect.DeepEqual(v, statementBody{"operation_id": batch["operation_id"], "replayed": replayed}) {
		t.Fatal("unexpected statement receipt")
	}
}

func TestFiscalStatementCompanyHTTP(t *testing.T) {
	x := expenseSplitFixture(t)
	other := secondCheckoutCompany(t, x)
	service := statementEntry(t, x, "SERVICE", 10000)
	a := statementFlow(t, x, service, "SETTLE", "IN", "SYNTHETIC-A001", 3000, 1)
	b := statementFlow(t, x, service, "SETTLE", "IN", "SYNTHETIC-B002", 7000, 2)
	a["revision"] = 3
	expense := statementEntry(t, x, "EXPENSE", 777)
	c := statementFlow(t, x, expense, "SETTLE", "OUT", "SYNTHETIC-C003", 777, 1)
	foreign := statementFlow(t, other, statementEntry(t, other, "SERVICE", 3000), "SETTLE", "IN", "SYNTHETIC-D004", 3000, 1)
	// The same reference and amount can independently belong to another company.
	twin := statementFlow(t, other, statementEntry(t, other, "SERVICE", 3000), "SETTLE", "IN", "SYNTHETIC-A001", 3000, 1)
	admin := x.as(t, "ADMIN", "ORG")
	batch := statementBatch(t, b, c, a)
	before, theirs := statementSnapshot(t, x), statementSnapshot(t, other)
	x.call(t, admin, fiscalCashCompare, statementReview(a), 403, "FORBIDDEN", "fin.payment.record")
	x.call(t, admin, fiscalCashReconcile, batch, 403, "FORBIDDEN", "fin.payment.record")

	unknown := statementWith(a, "reference", "SYNTHETIC-MISSING")
	unresolved := statementBody{"status": "UNRESOLVED"}
	compare := func(person matrixPerson, request statementBody, expected ...any) {
		t.Helper()
		got := x.call(t, person, fiscalCashCompare, request, 200, "", "")
		checkStatementPrivacy(t, got)
		if !reflect.DeepEqual(got, statementBody{"items": expected}) {
			t.Fatal("comparison changed the order, exposed evidence or returned an incorrect account")
		}
	}
	compare(x.finance, statementReview(foreign, c, unknown, b, a), unresolved, statementReady(t, x, c),
		unresolved, statementReady(t, x, b), statementReady(t, x, a))
	compare(x.owner, statementReview(statementWith(a, "direction", "OUT"), statementWith(c, "amount_centavos", 778)), unresolved, unresolved)
	if before != statementSnapshot(t, x) {
		t.Fatal("comparison changed the journal or created a receipt")
	}

	// A valid first line cannot commit when a later line names the wrong
	// organization, source, evidence or revision.
	for _, wrong := range []statementBody{
		foreign, twin, statementWith(c, "original_id", foreign["original_id"]),
		statementWith(c, "entry_id", onboardingID(t)), statementWith(c, "original_id", onboardingID(t)),
		statementWith(c, "direction", "IN"), statementWith(c, "amount_centavos", 778),
		statementWith(c, "reference", "SYNTHETIC-WRONG"), statementWith(c, "revision", 1),
	} {
		x.call(t, x.finance, fiscalCashReconcile, statementBatch(t, b, wrong), 409, "CONFLICT", "")
	}
	if before != statementSnapshot(t, x) || theirs != statementSnapshot(t, other) {
		t.Fatal("unresolved batch left partial entries")
	}

	// Inject a database failure on the second match in this disposable
	// fixture. Both the first match and all audit receipts must roll back.
	if _, err := x.f.Admin.Exec(t.Context(), `ALTER TABLE org_fiscal_cash ADD CONSTRAINT synthetic_statement_failure
		CHECK (kind <> 'MATCH' OR amount_centavos <> 777)`); err != nil {
		t.Fatal("install statement fault")
	}
	x.call(t, x.finance, fiscalCashReconcile, batch, 503, "UNAVAILABLE", "")
	if _, err := x.f.Admin.Exec(t.Context(), "ALTER TABLE org_fiscal_cash DROP CONSTRAINT synthetic_statement_failure"); err != nil {
		t.Fatal("remove statement fault")
	}
	if before != statementSnapshot(t, x) {
		t.Fatal("a partial match survived the database failure")
	}
	statementReceipt(t, x, x.finance, batch, false)
	after := statementSnapshot(t, x)
	statementReceipt(t, x, x.finance, batch, true)
	x.call(t, x.owner, fiscalCashReconcile, batch, 409, "OPERATION_ID_REUSED", "")
	for _, lines := range [][]statementBody{
		{a, c, b}, {b, c}, {b, statementWith(c, "amount_centavos", 778), a},
		{b, statementWith(c, "reference", "SYNTHETIC-OTHER"), a},
	} {
		x.call(t, x.finance, fiscalCashReconcile, statementWith(batch, "lines", lines), 409, "OPERATION_ID_REUSED", "")
	}
	compare(x.owner, statementReview(c, a, b), unresolved, unresolved, unresolved)
	x.call(t, x.owner, fiscalCashReconcile, statementBatch(t, statementWith(a, "revision", 5)), 409, "CONFLICT", "")
	if after != statementSnapshot(t, x) || theirs != statementSnapshot(t, other) {
		t.Fatal("replay or conflict altered history")
	}
	h := statementHistory(t, x, a)
	item, events := h["item"].(statementBody), h["events"].([]any)
	if item["revision"] != float64(5) || item["paid_centavos"] != float64(10000) || item["unmatched"] != float64(0) ||
		len(events) != 4 || events[0].(statementBody)["original_id"] != a["original_id"] || events[1].(statementBody)["original_id"] != b["original_id"] {
		t.Fatal("matches did not respect the shared reviewed revision and line order")
	}
	var ok bool
	err := x.f.Admin.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.cash.reconciled')=1
		AND EXISTS (SELECT FROM org_audit_events WHERE org_id=$1 AND operation_id=$2 AND actor_id=$3
			AND action='fiscal.cash.reconciled' AND target_type='fiscal.cash' AND target_id=$2)
		AND (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.cash.recorded')=6
		AND count(*)=3 AND count(DISTINCT (c.recorded_at,c.reporting_day,c.reporting_zone))=1
		AND bool_and(c.actor_membership_id=$4 AND a.actor_id=$3 AND a.action='fiscal.cash.recorded'
			AND a.target_type='fiscal.cash' AND a.target_id=$2 AND c.operation_id<>$2 AND c.reference_digest='')
		FROM org_fiscal_cash c JOIN org_audit_events a USING (org_id,operation_id)
		WHERE c.org_id=$1 AND c.kind='MATCH'`, x.scope.OrgID().String(), batch["operation_id"], x.finance.account, x.finance.member).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("missing parent, actor, child audit or single reporting instant")
	}
}

func TestFiscalStatementRefundAndPeriod(t *testing.T) {
	x := expenseSplitFixture(t)
	sale := statementEntry(t, x, "SERVICE", 1250)
	payment := statementFlow(t, x, sale, "SETTLE", "IN", "SYNTHETIC-PAID", 1250, 1)
	x.call(t, x.owner, fiscalPost, statementBody{"schema_version": 1, "operation_id": onboardingID(t),
		"kind": "RETURN", "original_id": sale}, 200, "", "")
	refund := statementFlow(t, x, sale, "REFUND", "OUT", "SYNTHETIC-REFUND", 1250, 3)
	old := statementBatch(t, statementWith(payment, "revision", 4), refund)
	x.call(t, x.finance, fiscalCashRecord, statementBody{"schema_version": 1, "operation_id": onboardingID(t),
		"entry_id": sale, "kind": "REVERSE", "revision": 4, "original_id": refund["original_id"]}, 200, "", "")
	x.call(t, x.owner, fiscalCashReconcile, old, 409, "CONFLICT", "")
	replacement := statementFlow(t, x, sale, "REFUND", "OUT", "SYNTHETIC-REPLACEMENT", 1250, 5)
	payment["revision"], refund["revision"] = 6, 6
	x.call(t, x.owner, fiscalCashReconcile, statementBatch(t, payment, refund), 409, "CONFLICT", "")
	got := x.call(t, x.finance, fiscalCashCompare, statementReview(refund, payment, replacement), 200, "", "")
	if !reflect.DeepEqual(got, statementBody{"items": []any{statementBody{"status": "UNRESOLVED"},
		statementReady(t, x, payment), statementReady(t, x, replacement)}}) {
		t.Fatal("reversed refund exposed or historical flow direction changed")
	}
	batch := statementBatch(t, replacement, payment)
	var month string
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM') FROM organizations WHERE org_id=$1", x.scope.OrgID().String()).Scan(&month); err != nil {
		t.Fatal("organization month")
	}
	totals := func() statementBody {
		t.Helper()
		v := x.call(t, x.finance, fiscalCashRead, statementBody{"month": month}, 200, "", "")
		delete(v, "items")
		delete(v, "unmatched")
		return v
	}
	before := totals()
	statementReceipt(t, x, x.owner, batch, false)
	item := statementHistory(t, x, payment)["item"].(statementBody)
	if item["state"] != "CANCELLED" || item["revision"] != float64(8) || item["unmatched"] != float64(0) ||
		item["paid_centavos"] != float64(0) || !reflect.DeepEqual(before, totals()) {
		t.Fatal("matching a refund changed cash flows or the corrected balance")
	}
	open := statementFlow(t, x, statementEntry(t, x, "EXPENSE", 300), "SETTLE", "OUT", "SYNTHETIC-OPEN", 300, 1)
	x.call(t, x.owner, "/finance/periods/"+month+"/close", statementBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	closed := statementSnapshot(t, x)
	statementReceipt(t, x, x.owner, batch, true)
	x.call(t, x.finance, fiscalCashReconcile, statementBatch(t, open), 409, "PERIOD_LOCKED", "")
	if closed != statementSnapshot(t, x) {
		t.Fatal("a closed period changed")
	}
}

func TestFiscalStatementLimitsAndFreshProof(t *testing.T) {
	x := expenseSplitFixture(t)
	const amount int64 = 50_000_000_000
	entry := statementEntry(t, x, "SERVICE", amount*20)
	lines := make([]statementBody, 20)
	for i := range lines {
		ref := fmt.Sprintf("SYNTHETIC-%054d", i+1)
		lines[i] = statementFlow(t, x, entry, "SETTLE", "IN", ref, amount, i+1)
		lines[i]["revision"] = 21
	}
	first, second := lines[0], lines[1]
	extra := statementWith(first, "reference", "SYNTHETIC-EXTRA")
	extra["original_id"] = onboardingID(t)
	oversized := append(lines, extra)
	batch := statementBatch(t, lines...)
	before := statementSnapshot(t, x)
	for _, invalid := range [][]statementBody{
		{}, oversized, {first, statementWith(second, "reference", first["reference"])},
		{statementWith(first, "reference", "bad")}, {statementWith(first, "direction", "CREDIT")},
		{statementWith(first, "amount_centavos", nil)}, {statementWith(first, "amount_centavos", 0)},
	} {
		x.call(t, x.finance, fiscalCashCompare, statementReview(invalid...), 400, "MALFORMED", "")
		x.call(t, x.finance, fiscalCashReconcile, statementBatch(t, invalid...), 400, "MALFORMED", "")
	}
	for _, invalid := range []statementBody{
		statementBatch(t, first, statementWith(second, "original_id", first["original_id"])),
		statementBatch(t, first, statementWith(second, "revision", 22)),
		statementBatch(t, statementWith(first, "entry_id", nil)),
		statementBatch(t, statementWith(first, "original_id", "invalid")),
		statementBatch(t, statementWith(first, "memo", "extra")),
		statementWith(batch, "revision", 21),
	} {
		x.call(t, x.owner, fiscalCashReconcile, invalid, 400, "MALFORMED", "")
	}
	x.call(t, x.owner, fiscalCashCompare, statementBody{"lines": []statementBody{first}}, 400, "MALFORMED", "")
	x.call(t, x.owner, fiscalCashCompare, statementWith(statementReview(first), "filename", "extra"), 400, "MALFORMED", "")
	if _, err := x.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',
		created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE id=$1`, x.owner.session); err != nil {
		t.Fatal("age owner proof")
	}
	got := x.call(t, x.owner, fiscalCashCompare, statementReview(lines...), 200, "", "")
	checkStatementPrivacy(t, got)
	items := got["items"].([]any)
	if len(items) != len(lines) {
		t.Fatal("maximum review window was truncated")
	}
	for i, v := range items {
		row := v.(statementBody)
		if row["status"] != "READY" || row["event"].(statementBody)["operation_id"] != lines[i]["original_id"] {
			t.Fatal("large review order")
		}
	}
	x.call(t, x.owner, fiscalCashReconcile, batch, 401, "FRESH_AUTH_REQUIRED", "")
	if before != statementSnapshot(t, x) {
		t.Fatal("invalid, stale or read-only request mutated the journal")
	}
	statementReceipt(t, x, x.finance, batch, false)
	h := statementHistory(t, x, first)
	if h["item"].(statementBody)["revision"] != float64(41) || len(h["events"].([]any)) != 40 {
		t.Fatal("partial maximum batch")
	}
}

func TestFiscalStatementDirectFinanceOnly(t *testing.T) {
	x := delegationHTTP(t)
	admin := x.person(t, "ADMIN", "ORG")
	entry, id := onboardingID(t), onboardingID(t)
	x.ask(t, x.owner, fiscalPost, statementBody{"schema_version": 1, "operation_id": entry, "kind": "SERVICE", "amount_centavos": 320}, 200, "", "")
	x.ask(t, x.owner, fiscalCashRecord, statementBody{"schema_version": 1, "operation_id": id, "entry_id": entry,
		"revision": 1, "kind": "SETTLE", "method": "PIX", "reference": "SYNTHETIC-AUTH", "amount_centavos": 320}, 200, "", "")
	line := statementBody{"entry_id": entry, "original_id": id, "revision": 2, "direction": "IN", "reference": "SYNTHETIC-AUTH", "amount_centavos": 320}
	batch := statementBatch(t, line)
	grant := x.give(t, x.owner, admin, statementBody{"role": "FINANCE"})
	denied := func() {
		t.Helper()
		if x.state(t, x.owner, grant) != "ACTIVE" {
			t.Fatal("missing active delegation")
		}
		x.ask(t, admin, fiscalCashCompare, statementReview(line), 403, "FORBIDDEN", "fin.payment.record")
		x.ask(t, admin, fiscalCashReconcile, batch, 403, "FORBIDDEN", "fin.payment.record")
	}
	denied()
	matrixAssign(t, x.deviceFixtureState, admin, "FINANCE", "ORG", "ACTIVE")
	x.ask(t, admin, fiscalCashCompare, statementReview(line), 200, "", "")
	if x.ask(t, admin, fiscalCashReconcile, batch, 200, "", "")["replayed"] != false {
		t.Fatal("denied request left a receipt")
	}
	matrixAssign(t, x.deviceFixtureState, admin, "ADMIN", "ORG", "ACTIVE")
	denied()
}

func TestFiscalStatementCompetingBatches(t *testing.T) {
	x := expenseSplitFixture(t)
	flow := func(ref string) statementBody {
		t.Helper()
		return statementFlow(t, x, statementEntry(t, x, "SERVICE", 125), "SETTLE", "IN", ref, 125, 1)
	}
	shared := flow("SYNTHETIC-SHARED")
	separate := []statementBody{flow("SYNTHETIC-LEFT"), flow("SYNTHETIC-RIGHT")}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var status [2]int
	for i, actor := range []matrixPerson{x.owner, x.finance} {
		data, err := json.Marshal(statementBatch(t, separate[i], shared))
		if err != nil {
			t.Fatal("race fixture")
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+fiscalCashReconcile, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.AddCookie(actor.cookie)
		r.Header.Set("X-CSRF", actor.csrf)
		wg.Go(func() {
			<-start
			w := httptest.NewRecorder()
			x.router.ServeHTTP(w, r)
			status[i] = w.Code
		})
	}
	close(start)
	wg.Wait()
	if status != [2]int{200, 409} && status != [2]int{409, 200} {
		t.Fatal("overlapping batches", status)
	}
	for i, line := range separate {
		event := statementHistory(t, x, line)["events"].([]any)
		if event[len(event)-1].(statementBody)["matched"] != (status[i] == 200) {
			t.Fatal("independent line from losing batch was committed")
		}
	}
	var ok bool
	err := x.f.Admin.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.cash.reconciled')=1
		AND (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.cash.recorded')=5
		AND count(*)=2 AND count(*) FILTER (WHERE original_id=$2)=1
		FROM org_fiscal_cash WHERE org_id=$1 AND kind='MATCH'`, x.scope.OrgID().String(), shared["original_id"]).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("competing statements left duplicate matches or orphaned receipts")
	}
}
