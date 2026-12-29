//go:build integration

package adapters_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync"
	"testing"
)

// B-BR-FIS-045. The label belongs to the immutable direct cost. A later
// correction reports in its own month against the original category.
func TestFiscalExpenseCategories(t *testing.T) { runFiscalBilling(t, "expenses") }

func (x splitFixture) testExpenses(t *testing.T) {
	t.Helper()
	type obj = map[string]any
	const post, report = "entries/post", "report/read"
	const jan, feb, mar = "2025-01-31 23:59", "2025-02-01 00:01", "2025-03-01 00:01"
	writer := x.integration(t, "ledger.write")
	reader := x.integration(t, "ledger.read")
	command := func(kind string, fields obj) obj {
		fields["kind"], fields["operation_id"], fields["schema_version"] = kind, onboardingID(t), 1
		return fields
	}
	direct := func(category string, amount int64) obj {
		body := command("EXPENSE", obj{"amount_centavos": amount})
		if category != "" {
			body["expense_category"] = category
		}
		return body
	}
	month := obj{"month": "2025-01", "include_expenses": true}
	rent := direct("RENT", 1200)
	driver := x.as(t, "DRIVER", "ORG")
	x.call(t, driver, fiscalPost, rent, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, driver, "/fiscal/"+report, month, 403, "FORBIDDEN", "fiscal.ledger.manage")
	writer.check(t, writer.sign(t, report, month, 0), 403, "FORBIDDEN", 0)
	reader.check(t, reader.sign(t, post, rent, 0), 403, "FORBIDDEN", 0)
	reject := func(c fiscalIntegration, action string, body obj, status int, code string) {
		t.Helper()
		x.call(t, x.owner, "/fiscal/"+action, body, status, code, "")
		c.check(t, c.sign(t, action, body, 0), status, code, 0)
	}
	before := statementSnapshot(t, x)
	for _, v := range []any{nil, "", true} {
		reject(writer, post, statementWith(rent, "expense_category", v), 400, "MALFORMED")
	}
	alias := direct("", 1)
	alias["EXPENSE_CATEGORY"] = "RENT"
	reject(writer, post, alias, 400, "MALFORMED")
	for _, kind := range []string{"SERVICE", "PURCHASE", "SALE", "WITHDRAWAL", "RETURN", "COUNT", "REVERSAL"} {
		reject(writer, post, statementWith(rent, "kind", kind), 400, "MALFORMED")
	}
	for _, category := range []string{"RENT ", "rent", "UNCLASSIFIED", "STOCK_CONSUMPTION", "Synthetic free text"} {
		reject(writer, post, direct(category, 50), 422, "VALIDATION_FAILED")
	}
	reject(writer, post, direct("OTHER", 0), 422, "VALIDATION_FAILED")
	for _, v := range []any{nil, "true", 1} {
		reject(reader, report, statementWith(month, "include_expenses", v), 400, "MALFORMED")
	}
	if statementSnapshot(t, x) != before {
		t.Fatal("invalid categories wrote a posting or receipt")
	}
	x.clients(t, 0, true)

	// Independent signed proof IDs compete for one business operation.
	// Exactly one fresh receipt and one free replay must survive the race.
	left, right := writer.sign(t, post, rent, 0), writer.sign(t, post, rent, 0)
	var a, b *httptest.ResponseRecorder
	var race sync.WaitGroup
	race.Go(func() { a = writer.do(left) })
	race.Go(func() { b = writer.do(right) })
	race.Wait()
	replayed := 0
	for _, reply := range []*httptest.ResponseRecorder{a, b} {
		var receipt obj
		if reply.Code != 200 || reply.Header().Get("X-Fiscal-Used") != "1" || json.Unmarshal(reply.Body.Bytes(), &receipt) != nil ||
			len(receipt) != 2 || receipt["operation_id"] != rent["operation_id"] {
			t.Fatal("concurrent signed expenses did not share one receipt")
		}
		if receipt["replayed"] == true {
			replayed++
		} else if receipt["replayed"] != false {
			t.Fatal("missing replay flag")
		}
	}
	if replayed != 1 {
		t.Fatal("concurrent expense charged twice")
	}
	omitted := maps.Clone(rent)
	delete(omitted, "expense_category")
	for _, changed := range []obj{omitted, statementWith(rent, "expense_category", "TAXES")} {
		writer.check(t, writer.sign(t, post, changed, 0), 409, "OPERATION_ID_REUSED", 0)
	}
	x.call(t, x.owner, fiscalPost, rent, 409, "OPERATION_ID_REUSED", "")
	x.clients(t, 1, true)

	entries := map[string]string{rent["operation_id"].(string): jan}
	labels := map[string]string{rent["operation_id"].(string): "RENT"}
	save := func(cmd obj, at string) string {
		t.Helper()
		id := cmd["operation_id"].(string)
		if x.call(t, x.owner, fiscalPost, cmd, 200, "", "")["replayed"] != false {
			t.Fatal("new posting replayed")
		}
		entries[id] = at
		if label, ok := cmd["expense_category"].(string); ok {
			labels[id] = label
		}
		return id
	}
	undo := func(id, at string) {
		t.Helper()
		save(command("REVERSAL", obj{"original_id": id}), at)
	}
	legacy := direct("", 75)
	old := save(legacy, jan)
	if x.call(t, x.owner, fiscalPost, legacy, 200, "", "")["replayed"] != true {
		t.Fatal("uncategorized expense is not replayable")
	}
	x.call(t, x.owner, fiscalPost, statementWith(legacy, "expense_category", "OTHER"), 409, "OPERATION_ID_REUSED", "")
	// Derive the pre-category binding independently of the current Go DTO.
	org := x.scope.OrgID().String()
	prior := fmt.Sprintf(`[1,"%s","%s","fiscal.entry.posted",{"kind":"EXPENSE","amount_centavos":75}]`, org, x.owner.member)
	var digest string
	err := x.f.Admin.QueryRow(t.Context(), "SELECT request_hash FROM org_audit_events WHERE org_id=$1 AND operation_id=$2", org, old).Scan(&digest)
	if err != nil || digest != fmt.Sprintf("%x", sha256.Sum256([]byte(prior))) {
		t.Fatal("omitting the category changed the legacy receipt identity")
	}
	temporary := direct("RENT", 350)
	sameMonth := save(temporary, jan)
	x.call(t, x.owner, fiscalPost, statementWith(temporary, "expense_category", "OTHER"), 409, "OPERATION_ID_REUSED", "")
	undo(sameMonth, jan)
	save(direct("TAXES", 1000000000000), jan)
	save(direct("TAXES", 17), jan)
	for i, category := range []string{"MAINTENANCE", "OTHER", "PAYROLL", "SERVICES", "TRANSPORT", "UTILITIES"} {
		save(direct(category, int64(i+1)), jan)
	}
	stock := func(kind, sku, at string, qty, amount int) string {
		t.Helper()
		body := command(kind, obj{"sku": sku, "quantity_milli": qty, "unit": "UN"})
		if amount != 0 {
			body["amount_centavos"] = amount
		}
		if kind == "COUNT" {
			body["expected_revision"] = 3
		}
		return save(body, at)
	}
	stock("PURCHASE", "PART", jan, 3000, 1000)
	withdrawal := stock("WITHDRAWAL", "PART", jan, 1000, 0)
	stock("PURCHASE", "GOODS", jan, 3000, 750)
	sale := stock("SALE", "GOODS", jan, 1000, 700)
	save(command("RETURN", obj{"original_id": sale}), jan)
	stock("COUNT", "GOODS", jan, 2000, 0)
	service := save(command("SERVICE", obj{"amount_centavos": 900}), jan)
	x.call(t, x.owner, fiscalSchedule, obj{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": service,
		"revision": 1, "schedule_revision": 0, "installments": []obj{{"due_date": "2025-01-31", "amount_centavos": 900}}}, 200, "", "")

	// Cash facts must not duplicate expenses, even across a cancellation.
	paid := statementFlow(t, x, old, "SETTLE", "OUT", "SYNTHETIC-EXPENSE", 75, 1)
	match := command("MATCH", maps.Clone(paid))
	x.call(t, x.finance, fiscalCashRecord, match, 200, "", "")
	undo(old, feb)
	refund := statementFlow(t, x, old, "REFUND", "IN", "SYNTHETIC-REFUND", 75, 4)
	undo(rent["operation_id"].(string), feb)
	undo(withdrawal, feb)
	// The rounded issue cost is zero. The stock bucket remains occupied,
	// but the unrelated reversal of a service must not create a bucket.
	stock("PURCHASE", "LOW", mar, 3000, 1)
	stock("WITHDRAWAL", "LOW", mar, 1, 0)
	undo(save(command("SERVICE", obj{"amount_centavos": 41}), mar), mar)
	cashMovementDates(t, x, entries, map[string]string{
		paid["original_id"].(string): jan, match["operation_id"].(string): jan, refund["original_id"].(string): feb,
	})

	used := 1
	signed := func(action string, body obj) obj {
		t.Helper()
		used++
		return reader.check(t, reader.sign(t, action, body, 0), 200, "", used)
	}
	before = statementSnapshot(t, x)
	overview := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.finance, "/fiscal/overview/read", obj{}, 200, "", ""))
	if len(overview["entries"].([]any)) != len(entries) || !reflect.DeepEqual(overview["entries"], signed("overview/read", obj{})["entries"]) {
		t.Fatal("unexpected ledger size or signed overview drift")
	}
	for _, raw := range overview["entries"].([]any) {
		entry := raw.(obj)
		want, explicit := labels[entry["operation_id"].(string)]
		label, present := entry["expense_category"]
		if present != explicit || present && (entry["kind"] != "EXPENSE" || label != want) {
			t.Fatal("entry omitted or inferred a direct expense label")
		}
	}
	reportFor := func(q obj) obj {
		t.Helper()
		portal := x.valid(t, "EnterpriseFiscalReport", x.call(t, x.finance, "/fiscal/"+report, q, 200, "", ""))
		if !reflect.DeepEqual(portal, signed(report, q)) {
			t.Fatal("private and signed reports differ")
		}
		return portal
	}
	plain := reportFor(obj{"month": "2025-01"})
	if len(plain) != 9 || !reflect.DeepEqual(plain, reportFor(statementWith(month, "include_expenses", false))) {
		t.Fatal("opt-out changed the legacy report")
	}
	bucket := func(category string, charged, reversed int64) obj {
		return obj{"category": category, "charges_centavos": strconv.FormatInt(charged, 10),
			"reversed_centavos": strconv.FormatInt(reversed, 10), "net_centavos": strconv.FormatInt(charged-reversed, 10)}
	}
	check := func(period, expense, result string, n int, rows []any) obj {
		t.Helper()
		page := reportFor(obj{"month": period, "include_expenses": true})
		if len(page) != 10 || page["entries"] != float64(n) || page["expense_centavos"] != expense ||
			page["result_centavos"] != result || !reflect.DeepEqual(page["expense_breakdown"], rows) {
			t.Fatalf("category totals, order or operating result for %s", period)
		}
		var sum int64
		for _, raw := range page["expense_breakdown"].([]any) {
			net, err := strconv.ParseInt(raw.(obj)["net_centavos"].(string), 10, 64)
			if err != nil {
				t.Fatal("non-integer category amount")
			}
			sum += net
		}
		if strconv.FormatInt(sum, 10) != expense {
			t.Fatal("category sum does not reconcile")
		}
		delete(page, "expense_breakdown")
		return page
	}
	detailed := check("2025-01", "1000000001646", "-1000000000996", 19, []any{
		bucket("MAINTENANCE", 1, 0), bucket("OTHER", 2, 0), bucket("PAYROLL", 3, 0),
		bucket("RENT", 1550, 350), bucket("SERVICES", 4, 0), bucket("STOCK_CONSUMPTION", 333, 0),
		bucket("TAXES", 1000000000017, 0), bucket("TRANSPORT", 5, 0), bucket("UNCLASSIFIED", 75, 0), bucket("UTILITIES", 6, 0),
	})
	if !reflect.DeepEqual(plain, detailed) || plain["revenue_centavos"] != "900" ||
		plain["cost_centavos"] != "0" || plain["adjustment_centavos"] != "-250" {
		t.Fatal("category reporting changed the existing financial projection")
	}
	check("2025-02", "-1608", "1608", 3, []any{
		bucket("RENT", 0, 1200), bucket("STOCK_CONSUMPTION", 0, 333), bucket("UNCLASSIFIED", 0, 75),
	})
	check("2025-03", "0", "0", 4, []any{bucket("STOCK_CONSUMPTION", 0, 0)})
	check("2025-04", "0", "0", 0, []any{})
	if statementSnapshot(t, x) != before {
		t.Fatal("reporting changed the journal")
	}
	// The same amount and ID with two different labels are competing
	// commands. Only the winning label can be recovered or reported.
	first := direct("TRANSPORT", 890)
	second := statementWith(first, "expense_category", "UTILITIES")
	var statusA, statusB int
	race.Go(func() {
		statusA = matrixCallStatus(t, x.deviceFixtureState, x.router, x.owner, x.base+fiscalPost, first)
	})
	race.Go(func() {
		statusB = matrixCallStatus(t, x.deviceFixtureState, x.router, x.owner, x.base+fiscalPost, second)
	})
	race.Wait()
	if statusB == 200 {
		first, second = second, first
		statusA, statusB = statusB, statusA
	}
	if statusA != 200 || statusB != 409 || x.call(t, x.owner, fiscalPost, first, 200, "", "")["replayed"] != true {
		t.Fatal("competing categories were not serialized by operation")
	}
	x.call(t, x.owner, fiscalPost, second, 409, "OPERATION_ID_REUSED", "")
	cashMovementDates(t, x, map[string]string{first["operation_id"].(string): "2025-05-01 00:01"}, nil)
	check("2025-05", "890", "-890", 1, []any{bucket(first["expense_category"].(string), 890, 0)})
	other := secondCheckoutCompany(t, x)
	isolated := other.call(t, other.owner, "/fiscal/"+report, month, 200, "", "")
	if isolated["expense_centavos"] != "0" || !reflect.DeepEqual(isolated["expense_breakdown"], []any{}) {
		t.Fatal("report leaked another company's categories")
	}
	x.clients(t, used, true)
}
