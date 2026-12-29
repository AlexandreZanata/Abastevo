//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
)

func TestFiscalCompanyHTTP(t *testing.T) {
	x := expenseSplitFixture(t)
	post := "/fiscal/entries/post"
	read := "/fiscal/overview/read"
	draft := "/fiscal/drafts/create"
	command := func() map[string]any { return map[string]any{"operation_id": onboardingID(t), "schema_version": 1} }
	entry := func(k string, q int) map[string]any {
		c := command()
		c["kind"] = k
		c["sku"] = "BETA"
		c["unit"] = "UN"
		c["quantity_milli"] = q
		c["amount_centavos"] = 200
		return c
	}
	buy := entry("PURCHASE", 2000)
	x.call(t, x.as(t, "DRIVER", "ORG"), read, map[string]any{}, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, x.owner, post, entry("SALE", 1000), 409, "STOCK_INSUFFICIENT", "")
	receipt := x.call(t, x.owner, post, buy, 200, "", "")
	if receipt["replayed"] != false {
		t.Fatal(receipt)
	}
	if x.call(t, x.owner, post, buy, 200, "", "")["replayed"] != true {
		t.Fatal("replay")
	}
	buy["quantity_milli"] = 1000
	x.call(t, x.owner, post, buy, 409, "OPERATION_ID_REUSED", "")
	sale := entry("SALE", 1000)
	x.call(t, x.finance, post, sale, 200, "", "")
	d := command()
	d["model"] = "55"
	d["sale_id"] = sale["operation_id"]
	x.call(t, x.owner, draft, d, 200, "", "")
	x.call(t, x.owner, fiscalDraftReview, serviceFacts(d["operation_id"]), 404, "NOT_FOUND", "")
	if len(x.call(t, x.owner, read, map[string]any{}, 200, "", "")["drafts"].([]any)) != 1 {
		t.Fatal("draft missing")
	}
	r := command()
	r["kind"] = "RETURN"
	r["original_id"] = sale["operation_id"]
	x.call(t, x.owner, post, r, 200, "", "")
	r["operation_id"] = onboardingID(t)
	x.call(t, x.owner, post, r, 409, "CONFLICT", "")
	view := x.call(t, x.owner, read, map[string]any{}, 200, "", "")
	if len(view["drafts"].([]any)) != 0 || len(view["entries"].([]any)) != 3 || view["items"].([]any)[0].(map[string]any)["quantity_milli"] != float64(2000) {
		t.Fatal("projection inconsistent", view)
	}
	var month string
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM') FROM organizations WHERE org_id=$1", x.scope.OrgID().String()).Scan(&month); err != nil {
		t.Fatal(err)
	}
	x.call(t, x.owner, "/finance/periods/"+month+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	x.call(t, x.owner, post, entry("PURCHASE", 1000), 409, "PERIOD_LOCKED", "")
	if x.call(t, x.finance, post, sale, 200, "", "")["replayed"] != true {
		t.Fatal("period closure hid committed receipt")
	}
}
func TestFiscalConcurrentReplay(t *testing.T) {
	x := expenseSplitFixture(t)
	payment := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "EXPENSE", "amount_centavos": 100}
	var group sync.WaitGroup
	for range 6 {
		group.Go(func() { x.call(t, x.owner, "/fiscal/entries/post", payment, 200, "", "") })
	}
	group.Wait()
	view := x.call(t, x.owner, "/fiscal/overview/read", map[string]any{}, 200, "", "")
	if len(view["entries"].([]any)) != 1 {
		t.Fatal("expense duplicated")
	}
	const post = "/fiscal/entries/post"
	sku := func(kind string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "sku": "LAST", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 400}
	}
	x.call(t, x.owner, post, sku("PURCHASE"), 200, "", "")
	start := make(chan struct{})
	statuses := make(chan int, 2)
	for _, person := range []matrixPerson{x.owner, x.finance} {
		body, err := json.Marshal(sku("SALE"))
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", deviceTestOrigin+x.base+post, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.AddCookie(person.cookie)
		r.Header.Set("X-CSRF", person.csrf)
		group.Go(func() { <-start; w := httptest.NewRecorder(); x.router.ServeHTTP(w, r); statuses <- w.Code })
	}
	close(start)
	group.Wait()
	close(statuses)
	codes := map[int]int{}
	for code := range statuses {
		codes[code]++
	}
	if codes[http.StatusOK] != 1 || codes[http.StatusConflict] != 1 {
		t.Fatal("competing sales", codes)
	}
	view = x.call(t, x.owner, "/fiscal/overview/read", map[string]any{}, 200, "", "")
	if len(view["entries"].([]any)) != 3 || view["items"].([]any)[0].(map[string]any)["quantity_milli"] != float64(0) {
		t.Fatal("oversold or lost last unit")
	}
}

func TestFiscalPagesAndFullCalendarMonth(t *testing.T) {
	x := expenseSplitFixture(t)
	post := "/fiscal/entries/post"
	read := "/fiscal/overview/read"
	report := "/fiscal/report/read"
	page := func(cursor string) map[string]any {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, read, map[string]any{"cursor": cursor}, 200, "", ""))
	}
	cmd := func() map[string]any { return map[string]any{"schema_version": 1, "operation_id": onboardingID(t)} }
	for i := range 102 {
		v := cmd()
		v["kind"] = "PURCHASE"
		v["sku"] = fmt.Sprintf("SKU-%03d", i)
		v["unit"] = "UN"
		v["quantity_milli"] = 1000
		v["amount_centavos"] = 700
		x.call(t, x.owner, post, v, 200, "", "")
	}
	v := cmd()
	v["kind"] = "SERVICE"
	v["amount_centavos"] = 4500
	x.call(t, x.owner, post, v, 200, "", "")
	d := cmd()
	d["model"] = "NFSE"
	d["sale_id"] = v["operation_id"]
	x.call(t, x.owner, "/fiscal/drafts/create", d, 200, "", "")
	first := page("")
	cursor := first["next_cursor"].(string)
	if len(first["items"].([]any)) != 100 || len(first["entries"].([]any)) != 100 || cursor == "" || first["more"] != true {
		t.Fatal("missing pagination")
	}
	v = cmd()
	v["kind"] = "EXPENSE"
	v["amount_centavos"] = 800
	x.call(t, x.finance, post, v, 200, "", "")
	last := page(cursor)
	if len(last["items"].([]any)) != 2 || len(last["entries"].([]any)) != 3 || len(last["drafts"].([]any)) != 0 || last["next_cursor"] != "" || last["more"] != false {
		t.Fatal("page repeated or mixed snapshots")
	}
	x.call(t, x.finance, read, map[string]any{"cursor": cursor}, 400, "MALFORMED", "")
	x.call(t, x.owner, read, map[string]any{"cursor": "invalid"}, 400, "MALFORMED", "")
	var month string
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM') FROM organizations WHERE org_id=$1", x.scope.OrgID().String()).Scan(&month); err != nil {
		t.Fatal(err)
	}
	m := x.valid(t, "EnterpriseFiscalReport", x.call(t, x.owner, report, map[string]any{"month": month}, 200, "", ""))
	if m["entries"] != float64(104) || m["open_drafts"] != float64(1) || m["result_centavos"] != "3700" || m["sales"] != float64(1) {
		t.Fatal("bad monthly summary", m)
	}
	x.call(t, x.owner, report, map[string]any{"month": "2026-13"}, 422, "VALIDATION_FAILED", "")
}

// Only the disposable database owner supplies the pre-existing pilot consent
// fixture. All application operations go through the ordinary restricted role.
func TestFiscalPilotAdmission(t *testing.T) {
	x := expenseSplitFixture(t)
	x.router = chi.NewRouter()
	if err := enterprisesuite.Register(x.router, enterprisesuite.Options{Enabled: true, Fiscal: true, PilotOnly: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{49}, 32), Pool: x.f.RuntimePool(t, 5), Accounts: x.accounts}); err != nil {
		t.Fatal(err)
	}
	const read = "/fiscal/overview/read"
	const post = "/fiscal/entries/post"
	request := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 600}
	if x.call(t, x.owner, read, map[string]any{}, 200, "", "")["billing"].(map[string]any)["can_write"] != false {
		t.Fatal("production fallback")
	}
	x.call(t, x.owner, post, request, 403, "ENTITLEMENT_REQUIRED", "")
	declaration := productCommand(t, 0, "Synthetic")
	x.call(t, x.owner, productSavePath, declaration, 403, "ENTITLEMENT_REQUIRED", "")
	tx, err := x.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role='replica'"); err != nil {
		t.Fatal(err)
	}
	if tag, err := tx.Exec(t.Context(), "UPDATE org_onboarding_commands SET terms_kind='PILOT',terms_version=$1,terms_digest=$2 WHERE kind='CREATED' AND org_id=$3", d.PilotTermsVersion, d.PilotTermsDigest, x.scope.OrgID().String()); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("pilot declaration", err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	x.call(t, x.owner, post, request, 200, "", "")
	v := x.call(t, x.owner, read, map[string]any{}, 200, "", "")
	if len(v["entries"].([]any)) != 1 || v["billing"].(map[string]any)["sales"] != false {
		t.Fatal("pilot should allow only test entries")
	}
	stockForProduct(t, x, "PURCHASE", 1000, 500)
	x.call(t, x.owner, productSavePath, declaration, 200, "", "")
	if productView(t, x, productBody{"sku": productSKU})["revision"] != float64(1) {
		t.Fatal("missing synthetic pilot declaration")
	}
	// B-BR-FIS-232. A pilot company names a party and keeps the person out.
	bare := productBody{"document": "", "street": "", "street_number": "", "district": "", "postal_code": ""}
	for field, value := range (productBody{"document": partyCPF, "state_registration": "01"}) {
		x.call(t, x.owner, partySavePath, partyCommand(t, onboardingID(t), 0, mergeParty(productBody{field: value}, bare)), 400, "MALFORMED", "")
	}
	x.call(t, x.owner, partySavePath, partyCommand(t, onboardingID(t), 0, bare), 200, "", "")
}

const fiscalDraftReview = "/fiscal/drafts/review"

func serviceFacts(id any) map[string]any {
	return map[string]any{"draft_id": id, "regime": "SIMPLES_ME_EPP", "competence": "2026-10-31", "provider_city": "5107925", "service_city": "5107925", "service_code": "010101"}
}

// BUC-FIS-NFSE-REVIEW never derives competence or gross revenue from cash.
func TestFiscalReviewPrivate(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = map[string]any
	sale, id := onboardingID(t), onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": sale, "kind": "SERVICE", "amount_centavos": 12345}, 200, "", "")
	x.call(t, x.owner, "/fiscal/drafts/create", obj{"schema_version": 1, "operation_id": id, "sale_id": sale, "model": "NFSE"}, 200, "", "")
	x.call(t, x.finance, fiscalCashRecord, obj{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "kind": "SETTLE", "entry_id": sale, "amount_centavos": 2345, "method": "PIX", "reference": "SYNTHETIC-3001"}, 200, "", "")
	x.call(t, x.owner, productReadPath, obj{"draft_id": id}, 404, "NOT_FOUND", "")
	facts := serviceFacts(id)
	x.call(t, x.as(t, "DRIVER", "ORG"), fiscalDraftReview, facts, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, x.finance, fiscalDraftReview, serviceFacts(sale), 404, "NOT_FOUND", "")
	x.call(t, x.finance, fiscalDraftReview, serviceFacts(onboardingID(t)), 404, "NOT_FOUND", "")
	for field, value := range (obj{"org_id": x.scope.OrgID().String(), "DRAFT_ID": id, "operation_id": id, "amount_centavos": 1, "customer": "extra", "xml": "extra", "competence": nil, "service_code": 123456}) {
		bad := maps.Clone(facts)
		bad[field] = value
		x.call(t, x.finance, fiscalDraftReview, bad, 400, "MALFORMED", "")
	}
	for field, value := range (obj{"draft_id": "other", "regime": "SIMPLES", "competence": "2027-02-29", "provider_city": "123", "service_city": "0000000", "service_code": "10101"}) {
		bad := maps.Clone(facts)
		bad[field] = value
		x.call(t, x.finance, fiscalDraftReview, bad, 422, "VALIDATION_FAILED", "")
	}
	today := func() string {
		t.Helper()
		var day string
		if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(statement_timestamp() AT TIME ZONE 'America/Cuiaba','YYYY-MM-DD')").Scan(&day); err != nil {
			t.Fatal(err)
		}
		return day
	}
	before := today()
	answer := x.call(t, x.finance, fiscalDraftReview, facts, 200, "", "")
	if day := answer["review_day"]; day != before && day != today() {
		t.Fatal("expected the server civil date in Sorriso")
	}
	x.valid(t, "EnterpriseFiscalReview", answer)
	if answer["issuance"] != "BLOCKED" || answer["amount_centavos"] != float64(12345) || answer["sale_id"] != sale || answer["draft_id"] != id || len(answer) != 6 {
		t.Fatal("review did not use the original service")
	}
	want := []any{"HISTORICAL_ROUTE", "VERIFY_CLASSIFICATION", "VERIFY_TAX_RULES", "VERIFY_CREDENTIALS"}
	if answer["review_day"].(string) < "2026-10-31" {
		want = append([]any{"FUTURE_COMPETENCE"}, want...)
	}
	if !slices.Equal(answer["findings"].([]any), want) {
		t.Fatal("incorrect competence or order")
	}
	matrixAssign(t, x.deviceFixtureState, x.finance, "FINANCE", "ORG", "NONE")
	x.call(t, x.finance, fiscalDraftReview, facts, 403, "FORBIDDEN", "fiscal.ledger.manage")
	// The owner of a second active organization has the same permission
	// but cannot review the first organization's open service draft.
	other := x.deviceFixtureState
	other.legalFixtureState = legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := other.onboarding.Repository.ActivateOrganization(t.Context(), other.scope, other.actor, other.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	owner := matrixNewPerson(t, other, x.router)
	matrixAssign(t, other, owner, "OWNER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + other.scope.OrgID().String()
	matrixCall(t, other, x.router, owner, base+"/fiscal/overview/read", obj{}, 200, "", "", nil)
	matrixCall(t, other, x.router, owner, base+fiscalDraftReview, facts, 404, "NOT_FOUND", "", nil)
	// Reuse the owner's cookie with a different organization path.
	matrixCall(t, x.deviceFixtureState, x.router, x.owner, "/v1/orgs/"+onboardingID(t)+fiscalDraftReview, facts, 404, "NOT_FOUND", "", nil)
	x.call(t, x.owner, fiscalDraftReview, facts, 200, "", "")
}

func TestFiscalServiceRefund(t *testing.T) {
	x := expenseSplitFixture(t)
	const post = "/fiscal/entries/post"
	const drafts = "/fiscal/drafts/create"
	const overview = "/fiscal/overview/read"
	sale := onboardingID(t)
	x.call(t, x.finance, post, map[string]any{"schema_version": 1, "operation_id": sale, "kind": "SERVICE", "amount_centavos": 12345}, 200, "", "")
	draft := func(model string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "sale_id": sale, "model": model}
	}
	open := draft("NFSE")
	x.call(t, x.owner, drafts, open, 200, "", "")
	facts := serviceFacts(open["operation_id"])
	x.call(t, x.owner, fiscalDraftReview, facts, 200, "", "")
	refund := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "original_id": sale, "kind": "RETURN"}
	x.call(t, x.finance, post, refund, 200, "", "")
	x.call(t, x.owner, fiscalDraftReview, facts, 404, "NOT_FOUND", "")
	if x.call(t, x.finance, post, refund, 200, "", "")["replayed"] != true {
		t.Fatal("refund was not replayed")
	}
	view := x.call(t, x.owner, overview, map[string]any{}, 200, "", "")
	entries := view["entries"].([]any)
	if len(entries) != 2 || len(view["items"].([]any)) != 0 || len(view["drafts"].([]any)) != 0 {
		t.Fatal("a service refund must clear its draft and leave no stock")
	}
	if entries[0].(map[string]any)["revenue_centavos"] != float64(-12345) || entries[1].(map[string]any)["revenue_centavos"] != float64(12345) {
		t.Fatal("service revenue was not fully reversed")
	}
	x.call(t, x.owner, drafts, draft("NFSE"), 409, "CONFLICT", "")
	refund["operation_id"] = onboardingID(t)
	x.call(t, x.owner, post, refund, 409, "CONFLICT", "")
}

func TestFiscalStaleCount(t *testing.T) {
	x := expenseSplitFixture(t)
	const post = "/fiscal/entries/post"
	const overview = "/fiscal/overview/read"
	stock := func(kind string, q int) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "sku": "COUNT-A", "unit": "UN", "kind": kind, "quantity_milli": q}
	}
	initial := stock("COUNT", 100000)
	initial["amount_centavos"] = 10000
	x.call(t, x.owner, post, initial, 422, "VALIDATION_FAILED", "")
	initial["expected_revision"] = 0
	x.call(t, x.owner, post, initial, 200, "", "")
	read := func(q, rev float64) {
		t.Helper()
		view := x.call(t, x.owner, overview, map[string]any{}, 200, "", "")
		item := view["items"].([]any)[0].(map[string]any)
		if item["quantity_milli"] != q || item["revision"] != rev {
			t.Fatal("wrong balance or revision", item)
		}
	}
	read(100000, 1)
	count := stock("COUNT", 90000)
	count["expected_revision"] = 1
	buy := stock("PURCHASE", 50000)
	buy["amount_centavos"] = 5000
	x.call(t, x.finance, post, buy, 200, "", "")
	x.call(t, x.owner, post, count, 409, "STOCK_CHANGED", "")
	read(150000, 2)
	if x.call(t, x.owner, post, initial, 200, "", "")["replayed"] != true {
		t.Fatal("lost original receipt")
	}
	fresh := stock("COUNT", 140000)
	fresh["expected_revision"] = 2
	x.call(t, x.owner, post, fresh, 200, "", "")
	read(140000, 3)
}

func TestFiscalEntryFactsStayBoundToOverview(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = map[string]any
	create := func() string {
		t.Helper()
		id := onboardingID(t)
		x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": id, "kind": "SERVICE", "amount_centavos": 250}, 200, "", "")
		return id
	}
	prepare := func(id string) {
		t.Helper()
		x.call(t, x.owner, "/fiscal/drafts/create", obj{"schema_version": 1, "operation_id": onboardingID(t), "sale_id": id, "model": "NFSE"}, 200, "", "")
	}
	correct := func(id string) {
		t.Helper()
		x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": onboardingID(t), "original_id": id, "kind": "RETURN"}, 200, "", "")
	}
	page := func(cursor string) obj {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", obj{"cursor": cursor}, 200, "", ""))
	}
	old, late := create(), create()
	prepare(old)
	for range 100 {
		create()
	}
	correct(old)
	first := page("")
	prepare(late)
	correct(late)
	check := func(cursor string, changed bool) {
		t.Helper()
		entries := page(cursor)["entries"].([]any)
		seen := 0
		for _, v := range entries {
			r := v.(obj)
			if r["operation_id"] != old && r["operation_id"] != late {
				continue
			}
			seen++
			if r["operation_id"] == old || changed {
				if r["corrected"] != true || r["draft_model"] != "NFSE" {
					t.Fatal("missing cross-page facts")
				}
			} else if r["corrected"] != nil || r["draft_model"] != nil {
				t.Fatal("post-cutoff correction or draft changed the frozen page")
			}
		}
		if seen != 2 {
			t.Fatal("source rows")
		}
	}
	check(first["next_cursor"].(string), false)
	check(page("")["next_cursor"].(string), true)
}
