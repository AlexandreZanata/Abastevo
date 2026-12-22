//go:build integration

package adapters_test

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// payableState drives what one company owes its suppliers. The finance person
// is neither the owner nor the author of an expense.
type payableState struct {
	advanceState
	amends  amendsFixture
	schemas openapi3.Schemas
}

func payableHTTP(t *testing.T) payableState {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test location")
	}
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join(filepath.Dir(source), "../../../../../contracts/openapi/v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	a := fuelingAmendsFixture(t)
	x := payableState{advanceState: advanceState{expenseState: a.expenseState, router: a.router, owner: a.owner, finance: a.finance, org: a.scope.OrgID().String(), base: a.base}, amends: a, schemas: document.Components.Schemas}
	// It covers every expense, so costsAgree can read the budget facts.
	x.ask(t, x.owner, "/budgets/lines/create", advanceCommand(t, 0, map[string]any{"period_start": "2026-01-01", "period_end": "2036-01-01", "dimension": "ORGANIZATION", "limit_centavos": "900000000"}), 200, "")
	return x
}

// says sends one request of the finance person and checks its answer against
// the published schema.
func (x payableState) says(t *testing.T, schema, path string, body map[string]any) map[string]any {
	t.Helper()
	got := x.ask(t, x.finance, path, body, 200, "")
	if err := x.schemas[schema].Value.VisitJSON(got); err != nil {
		t.Fatal(path, "violates its contract", err, got)
	}
	return got
}

// supplier registers one; the station also has a document and a contact.
func (x payableState) supplier(t *testing.T, name string) string {
	t.Helper()
	fields := map[string]any{"kinds": []string{"WORKSHOP"}, "name": name}
	if name == "Posto da Serra" {
		fields = map[string]any{"kinds": []string{"STATION"}, "name": name, "document": "11222333000181", "contact": "Synthetic desk"}
	}
	return x.ask(t, x.owner, "/fleet/suppliers/create", advanceCommand(t, 0, fields), 201, "")["supplier_id"].(string)
}

// fuel stores one approved company-paid fueling and answers its expense.
func (x payableState) fuel(t *testing.T, paid, reading, method string) (fueling, expense string) {
	t.Helper()
	fueling, _ = x.amends.buy(t, paid, paid, reading, func(p map[string]any) { p["unit_price"], p["payment_method"] = "10000", method })
	return fueling, x.value(t, `SELECT id::text FROM org_expenses WHERE org_id=$1 AND fueling_id=$2`, fueling)
}

func (x payableState) link(t *testing.T, fueling, supplier string, revision int) {
	t.Helper()
	x.ask(t, x.owner, "/fuelings/"+fueling+"/place/link", advanceCommand(t, 0, map[string]any{"link_revision": revision, "supplier_id": supplier}), 200, "")
}

func owing(t *testing.T, supplier, amount string, expenses ...string) map[string]any {
	t.Helper()
	return advanceCommand(t, 0, map[string]any{"supplier_id": supplier, "expense_ids": expenses, "amount_centavos": amount})
}

func (x payableState) owe(t *testing.T, supplier, amount string, expenses ...string) string {
	t.Helper()
	body := owing(t, supplier, amount, expenses...)
	got := x.says(t, "EnterprisePayableEntryResult", "/payables/create", body)
	if got["payable_id"] != body["operation_id"] || got["entry_id"] != body["operation_id"] || got["revision"] != float64(1) || got["replayed"] != false {
		t.Fatal("payable not recorded", got)
	}
	return got["payable_id"].(string)
}

func (x payableState) paying(t *testing.T, revision int, amount string) map[string]any {
	t.Helper()
	return advanceCommand(t, revision, map[string]any{"amount_centavos": amount, "paid_on": x.today(t), "method": "BANK_SLIP"})
}

func (x payableState) stopping(t *testing.T, revision int) map[string]any {
	t.Helper()
	return advanceCommand(t, revision, map[string]any{"reason": "Synthetic wrong supplier"})
}

// owes proves the exact balance of one payable: its lines add up to what is
// owed, its entries to what was paid, and the database says the same.
func (x payableState) owes(t *testing.T, id, state string, revision int, owed, paid int64) map[string]any {
	t.Helper()
	view := x.says(t, "EnterprisePayableView", "/payables/"+id+"/read", map[string]any{})
	text := func(n int64) string { return strconv.FormatInt(n, 10) }
	if view["state"] != state || view["revision"] != float64(revision) || view["owed_centavos"] != text(owed) || view["paid_centavos"] != text(paid) || view["remaining_centavos"] != text(max(0, owed-paid)) {
		t.Fatal("balance", state, revision, owed, paid, view)
	}
	number := func(raw any) int64 {
		n, err := strconv.ParseInt(raw.(string), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	var lines, entries int64
	for _, raw := range view["lines"].([]any) {
		lines += number(raw.(map[string]any)["amount_centavos"])
	}
	for _, raw := range view["entries"].([]any) {
		switch e := raw.(map[string]any); e["kind"] {
		case "PAYMENT":
			entries += number(e["amount_centavos"])
		case "REVERSAL":
			entries -= number(e["amount_centavos"])
		}
	}
	if state != "CANCELLED" && lines != owed || entries != paid || len(view["entries"].([]any)) != revision {
		t.Fatal("lines or entries do not add up", lines, entries, view)
	}
	x.costsAgree(t)
	return view
}

// costsAgree proves that the amount of a payable is the cost that every other
// reader counts (EDR-447): the view against the reviewed costs of the reports
// and against the budget facts.
func (x payableState) costsAgree(t *testing.T) {
	t.Helper()
	rows, err := intelligence.New(x.f.Admin).ReviewedCosts(t.Context(), intelligence.ReviewedCostsParams{OrgID: x.org})
	if err != nil {
		t.Fatal(err)
	}
	reports := map[string]int64{}
	for _, r := range rows {
		reports[r.ID] = 0
		if r.ReviewState == "APPROVED" {
			reports[r.ID] = r.CompanyCentavos
		}
	}
	found, err := x.f.Admin.Query(t.Context(), `SELECT c.expense_id::text,c.cost_centavos::bigint,
	 COALESCE((SELECT b.company_centavos FROM org_budget_facts b WHERE (b.org_id,b.expense_id)=(c.org_id,c.expense_id) AND b.review_state='APPROVED' LIMIT 1),0)::bigint,
	 COALESCE((SELECT a.payer FROM org_expense_review_entries a WHERE (a.org_id,a.expense_id)=(e.org_id,e.id) ORDER BY a.sequence DESC LIMIT 1),e.payer)
	 FROM org_company_costs c JOIN org_expenses e ON (e.org_id,e.id)=(c.org_id,c.expense_id) WHERE c.org_id=$1`, x.org)
	if err != nil {
		t.Fatal(err)
	}
	type cost struct {
		id, payer     string
		view, budgets int64
	}
	costs, err := pgx.CollectRows(found, func(row pgx.CollectableRow) (c cost, err error) {
		err = row.Scan(&c.id, &c.view, &c.budgets, &c.payer)
		return c, err
	})
	if err != nil || len(costs) != len(reports) {
		t.Fatal("costs", err, len(costs), len(reports))
	}
	for _, c := range costs {
		want := reports[c.id]
		if c.budgets != want {
			t.Fatal("budgets and reports disagree", c, want)
		}
		if c.payer == "EMPLOYEE" {
			want = 0
		}
		if c.view != want {
			t.Fatal("the payable reads another cost", c, want)
		}
	}
}

// costs is everything that shows a cost: indicators, budgets and the accounting
// file.
func (x payableState) costs(t *testing.T) string {
	t.Helper()
	kpis := x.amends.kpis(t, map[string]any{"dimension": "ORG", "include_pending": true})
	return string(mustJSON(t, []any{kpis["IND-001"], kpis["IND-008"], x.ask(t, x.owner, "/budgets/lines/list", map[string]any{}, 200, "")["lines"], string(x.amends.download(t, "fin.accounting_competence.csv"))}))
}

// B-BR-EMP-820..824, 827: the invoice of the month from the expenses to the
// last payment, every refusal on the way, and not one cost changed.
func TestPayableIsRecordedPaidReversedAndCancelled(t *testing.T) {
	x := payableHTTP(t)
	station, workshop, closed := x.supplier(t, "Posto da Serra"), x.supplier(t, "Oficina Central"), x.supplier(t, "Posto Fechado")
	x.ask(t, x.owner, "/fleet/suppliers/"+closed+"/archive", advanceCommand(t, 1, nil), 200, "")
	first, a := x.fuel(t, "81240", "184190000", "SUPPLIER_ACCOUNT")
	_, b := x.fuel(t, "64000", "184790000", "PIX")
	toll := x.cost(t, "COMPANY", "9735", true)
	waiting, employee := x.cost(t, "COMPANY", "777", false), x.cost(t, "EMPLOYEE", "3250", true)
	x.link(t, first, station, 0)
	before := x.costs(t)

	// Only approved company-paid expenses are offered, with the linked supplier.
	offered := func(body map[string]any) map[string]map[string]any {
		t.Helper()
		out := map[string]map[string]any{}
		for _, raw := range x.says(t, "EnterprisePayableExpensePage", "/payables/expenses/list", body)["items"].([]any) {
			item := raw.(map[string]any)
			out[item["expense_id"].(string)] = item
		}
		return out
	}
	all := offered(map[string]any{})
	if len(all) != 3 || all[a]["supplier_id"] != station || all[a]["supplier_name"] != "Posto da Serra" || all[a]["payment_method"] != "SUPPLIER_ACCOUNT" || all[a]["amount_centavos"] != "81240" ||
		all[b]["supplier_id"] != nil || all[b]["payment_method"] != "PIX" || all[toll]["payment_method"] != nil || all[toll]["category"] != "TOLL" {
		t.Fatal("expenses without a payable", all)
	}
	if got := offered(map[string]any{"supplier_id": station}); len(got) != 1 || got[a] == nil {
		t.Fatal("expenses of one supplier", got)
	}
	if got := offered(map[string]any{"on_account": true}); len(got) != 1 || got[a] == nil {
		t.Fatal("expenses on account", got)
	}
	seen, cursor := map[string]bool{}, ""
	for range 3 {
		body := map[string]any{"limit": 1}
		if cursor != "" {
			body["cursor"] = cursor
		}
		page := x.ask(t, x.finance, "/payables/expenses/list", body, 200, "")
		seen[page["items"].([]any)[0].(map[string]any)["expense_id"].(string)] = true
		cursor = page["next_cursor"].(string)
	}
	if len(seen) != 3 || cursor != "" {
		t.Fatal("pages of expenses", seen, cursor)
	}
	x.ask(t, x.finance, "/payables/expenses/list", map[string]any{"history": true}, 400, "MALFORMED")
	x.ask(t, x.finance, "/payables/list", map[string]any{"on_account": true}, 400, "MALFORMED")
	x.ask(t, x.finance, "/payables/list", map[string]any{"supplier_id": "x"}, 400, "MALFORMED")

	with := func(body map[string]any, key string, value any) map[string]any { body[key] = value; return body }
	for name, c := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"another sum":          {owing(t, station, "81241", a), 409, "CONFLICT"},
		"no amount":            {owing(t, station, "812.40", a), 422, "VALIDATION_FAILED"},
		"no expense":           {owing(t, station, "81240"), 422, "VALIDATION_FAILED"},
		"the same twice":       {owing(t, station, "162480", a, a), 422, "VALIDATION_FAILED"},
		"not approved":         {owing(t, station, "777", waiting), 422, "VALIDATION_FAILED"},
		"paid by an employee":  {owing(t, station, "3250", employee), 422, "VALIDATION_FAILED"},
		"unknown expense":      {owing(t, station, "81240", onboardingID(t)), 422, "VALIDATION_FAILED"},
		"unknown supplier":     {owing(t, onboardingID(t), "81240", a), 422, "VALIDATION_FAILED"},
		"archived supplier":    {owing(t, closed, "81240", a), 422, "VALIDATION_FAILED"},
		"no such due day":      {with(owing(t, station, "81240", a), "due_on", "2026-02-30"), 422, "VALIDATION_FAILED"},
		"a number of 61 signs": {with(owing(t, station, "81240", a), "document_number", strings.Repeat("9", 61)), 422, "VALIDATION_FAILED"},
	} {
		t.Log(name)
		x.ask(t, x.finance, "/payables/create", c.body, c.status, c.code)
	}
	auditor := matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, auditor, "AUDITOR", "ORG", "ACTIVE")
	x.ask(t, auditor, "/payables/list", map[string]any{}, 403, "FORBIDDEN")
	x.ask(t, auditor, "/payables/expenses/list", map[string]any{}, 403, "FORBIDDEN")
	x.ask(t, auditor, "/payables/create", owing(t, station, "81240", a), 403, "FORBIDDEN")

	// One invoice of three expenses. The supplier may differ from the linked one.
	record := owing(t, workshop, "154975", a, b, toll)
	record["document_number"], record["due_on"] = "NF 4512", "2036-01-10"
	got := x.says(t, "EnterprisePayableEntryResult", "/payables/create", record)
	id := got["payable_id"].(string)
	if again := x.says(t, "EnterprisePayableEntryResult", "/payables/create", record); again["replayed"] != true || again["payable_id"] != id || again["revision"] != float64(1) {
		t.Fatal("the record did not replay", again)
	}
	record["document_number"] = "NF 4513"
	x.ask(t, x.finance, "/payables/create", record, 409, "OPERATION_ID_REUSED")
	view := x.owes(t, id, "OPEN", 1, 154975, 0)
	lines := view["lines"].([]any)
	if view["document_number"] != "NF 4512" || view["due_on"] != "2036-01-10" || view["overdue"] != false || view["supplier_name"] != "Oficina Central" || view["expenses"] != float64(3) || len(lines) != 3 ||
		lines[0].(map[string]any)["expense_id"] != a || lines[0].(map[string]any)["linked_supplier_name"] != "Posto da Serra" || lines[2].(map[string]any)["expense_id"] != toll || lines[1].(map[string]any)["linked_supplier_name"] != nil {
		t.Fatal("payable", view)
	}
	if shown := string(mustJSON(t, view)); strings.Contains(shown, "11222333") || strings.Contains(shown, "Synthetic desk") {
		t.Fatal("the payable shows the document or the contact of a supplier", view)
	}
	if left := offered(map[string]any{}); len(left) != 0 {
		t.Fatal("an expense of a payable is still offered", left)
	}
	x.ask(t, x.finance, "/payables/create", owing(t, station, "81240", a), 409, "CONFLICT")

	path := "/payables/" + id
	x.ask(t, auditor, path+"/read", map[string]any{}, 403, "FORBIDDEN")
	x.ask(t, auditor, path+"/pay", x.paying(t, 1, "1"), 403, "FORBIDDEN")
	x.ask(t, auditor, path+"/cancel", x.stopping(t, 1), 403, "FORBIDDEN")
	x.ask(t, x.finance, path+"/pay", x.paying(t, 1, "154976"), 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, path+"/pay", x.paying(t, 1, "0"), 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, path+"/pay", with(x.paying(t, 1, "1"), "method", "PAYROLL"), 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, path+"/pay", with(x.paying(t, 1, "1"), "paid_on", time.Now().AddDate(0, 0, 3).Format(time.DateOnly)), 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, path+"/pay", with(x.paying(t, 1, "1"), "paid_on", time.Now().AddDate(0, 0, -9).Format(time.DateOnly)), 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, "/payables/"+onboardingID(t)+"/pay", x.paying(t, 1, "1"), 404, "NOT_FOUND")
	x.ask(t, x.finance, "/payables/"+onboardingID(t)+"/read", map[string]any{}, 404, "NOT_FOUND")
	pay := x.paying(t, 1, "100000")
	if got := x.says(t, "EnterprisePayableEntryResult", path+"/pay", pay); got["revision"] != float64(2) || got["replayed"] != false {
		t.Fatal("payment", got)
	}
	if got := x.says(t, "EnterprisePayableEntryResult", path+"/pay", pay); got["revision"] != float64(2) || got["replayed"] != true {
		t.Fatal("replayed payment", got)
	}
	x.ask(t, x.finance, path+"/pay", with(pay, "amount_centavos", "99999"), 409, "OPERATION_ID_REUSED")
	x.ask(t, x.finance, path+"/pay", x.paying(t, 1, "54975"), 409, "CONFLICT")
	x.owes(t, id, "PARTIALLY_SETTLED", 2, 154975, 100000)
	x.ask(t, x.finance, path+"/cancel", x.stopping(t, 2), 409, "CONFLICT")
	rest := x.paying(t, 2, "54975")
	x.ask(t, x.finance, path+"/pay", rest, 200, "")
	x.owes(t, id, "SETTLED", 3, 154975, 154975)
	x.ask(t, x.finance, path+"/pay", x.paying(t, 3, "1"), 422, "VALIDATION_FAILED")
	if page := x.says(t, "EnterprisePayablePage", "/payables/list", map[string]any{}); len(page["items"].([]any)) != 0 || page["open_records"] != float64(0) || page["open_centavos"] != "0" {
		t.Fatal("a settled payable is still open", page)
	}

	// A payment is undone once; without a standing payment the record can go.
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 3, onboardingID(t)), 404, "NOT_FOUND")
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 3, id), 404, "NOT_FOUND")
	x.ask(t, x.finance, path+"/reverse", with(x.undoing(t, 3, rest["operation_id"].(string)), "reason", ""), 422, "VALIDATION_FAILED")
	back := x.undoing(t, 3, rest["operation_id"].(string))
	for _, replayed := range []bool{false, true} {
		if got := x.says(t, "EnterprisePayableEntryResult", path+"/reverse", back); got["revision"] != float64(4) || got["replayed"] != replayed {
			t.Fatal("reversal", got)
		}
	}
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 4, rest["operation_id"].(string)), 409, "CONFLICT")
	view = x.owes(t, id, "PARTIALLY_SETTLED", 4, 154975, 100000)
	if last := view["entries"].([]any)[3].(map[string]any); last["kind"] != "REVERSAL" || last["amount_centavos"] != "54975" || last["method"] != "BANK_SLIP" || last["reversed_entry_id"] != rest["operation_id"] {
		t.Fatal("the reversal copies the payment", last)
	}
	x.ask(t, x.finance, path+"/reverse", x.undoing(t, 4, pay["operation_id"].(string)), 200, "")
	x.ask(t, x.finance, path+"/cancel", x.stopping(t, 4), 409, "CONFLICT")
	x.ask(t, x.finance, path+"/cancel", with(x.stopping(t, 5), "reason", " "), 422, "VALIDATION_FAILED")
	stop := x.stopping(t, 5)
	for _, replayed := range []bool{false, true} {
		if got := x.says(t, "EnterprisePayableEntryResult", path+"/cancel", stop); got["revision"] != float64(6) || got["replayed"] != replayed {
			t.Fatal("cancellation", got)
		}
	}
	x.owes(t, id, "CANCELLED", 6, 0, 0)
	x.ask(t, x.finance, path+"/pay", x.paying(t, 6, "1"), 409, "CONFLICT")
	x.ask(t, x.finance, path+"/cancel", x.stopping(t, 6), 409, "CONFLICT")
	if left := offered(map[string]any{}); len(left) != 3 {
		t.Fatal("the expenses of a cancelled payable are not free", left)
	}
	again := x.owe(t, station, "90975", a, toll)
	x.owes(t, again, "OPEN", 1, 90975, 0)
	if got := x.costs(t); got != before {
		t.Fatalf("a payable changed a cost\nbefore %s\nafter %s", before, got)
	}
	// The trail has no amount, number or text.
	if leaks := x.value(t, `SELECT count(*)||' '||count(*) FILTER(WHERE to_jsonb(a)::text ~ '[^0-9a-f.-](154975|100000|54975|4512)[^0-9a-f.-]|Synthetic') FROM org_audit_events a WHERE a.org_id=$1 AND a.target_type='expense.payable'`); leaks != "7 0" {
		t.Fatal("audit events", leaks)
	}
}

// B-BR-EMP-821, 825, 826: a lower approval, a correction in both directions and
// a void. What is owed always is what the expenses cost now.
func TestPayableFollowsWhatItsExpensesCostNow(t *testing.T) {
	x := payableHTTP(t)
	station := x.supplier(t, "Posto da Serra")
	parking := x.cost(t, "COMPANY", "6010", false)
	x.ask(t, x.owner, "/expenses/"+parking+"/review/decide", advanceCommand(t, 1, map[string]any{"decision": "OPEN"}), 200, "")
	x.ask(t, x.owner, "/expenses/"+parking+"/review/decide", advanceCommand(t, 2, map[string]any{"decision": "APPROVE", "approved_company_centavos": "4000", "reason": "Two hours were private"}), 200, "")
	fueling, fuel := x.fuel(t, "20000", "184190000", "SUPPLIER_ACCOUNT")
	other, second := x.fuel(t, "7100", "184790000", "SUPPLIER_ACCOUNT")
	x.ask(t, x.finance, "/payables/create", owing(t, station, "26010", parking, fuel), 409, "CONFLICT")
	id, alone := x.owe(t, station, "24000", parking, fuel), x.owe(t, station, "7100", second)
	paid := x.paying(t, 1, "24000")
	x.ask(t, x.finance, "/payables/"+id+"/pay", paid, 200, "")
	x.owes(t, id, "SETTLED", 2, 24000, 24000)

	correct := func(sequence int, value string) {
		t.Helper()
		x.amends.decide(t, fueling, "APPROVE", sequence, x.amends.propose(t, fueling, sequence, value, value, "FULL", 200, ""), nil, 200, "")
	}
	// A proposal alone changes nothing; the approved correction does.
	x.amends.decide(t, fueling, "REFUSE", 3, x.amends.propose(t, fueling, 3, "15000", "15000", "FULL", 200, ""), nil, 200, "")
	x.owes(t, id, "SETTLED", 2, 24000, 24000)
	correct(3, "15000")
	x.owes(t, id, "OVERPAID", 2, 19000, 24000)
	page := x.says(t, "EnterprisePayablePage", "/payables/list", map[string]any{})
	if len(page["items"].([]any)) != 2 || page["open_records"] != float64(1) || page["open_centavos"] != "7100" {
		t.Fatal("an overpaid payable waits in the list and is not open", page)
	}
	x.ask(t, x.finance, "/payables/"+id+"/pay", x.paying(t, 2, "1"), 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, "/payables/"+id+"/cancel", x.stopping(t, 2), 409, "CONFLICT")
	correct(4, "21500")
	x.owes(t, id, "PARTIALLY_SETTLED", 2, 25500, 24000)
	x.ask(t, x.finance, "/payables/"+id+"/pay", x.paying(t, 2, "1500"), 200, "")
	x.owes(t, id, "SETTLED", 3, 25500, 25500)
	x.ask(t, x.owner, "/fuelings/"+fueling+"/void", advanceCommand(t, 5, map[string]any{"reason": "Synthetic wrong vehicle", "fuel_entered_tank": false}), 200, "")
	view := x.owes(t, id, "OVERPAID", 3, 4000, 25500)
	if line := view["lines"].([]any)[1].(map[string]any); line["expense_id"] != fuel || line["amount_centavos"] != "0" {
		t.Fatal("the voided line", line)
	}
	x.ask(t, x.finance, "/payables/"+id+"/reverse", x.undoing(t, 3, paid["operation_id"].(string)), 200, "")
	x.owes(t, id, "PARTIALLY_SETTLED", 4, 4000, 1500)

	// The only expense is voided before any payment: nothing is owed or paid.
	x.ask(t, x.owner, "/fuelings/"+other+"/void", advanceCommand(t, 3, map[string]any{"reason": "Synthetic repeated note", "fuel_entered_tank": false}), 200, "")
	x.owes(t, alone, "SETTLED", 1, 0, 0)
	x.ask(t, x.finance, "/payables/"+alone+"/pay", x.paying(t, 1, "1"), 422, "VALIDATION_FAILED")
	x.ask(t, x.finance, "/payables/"+alone+"/cancel", x.stopping(t, 1), 200, "")
	x.owes(t, alone, "CANCELLED", 2, 0, 0)
	if got := x.says(t, "EnterprisePayableExpensePage", "/payables/expenses/list", map[string]any{})["items"].([]any); len(got) != 0 {
		t.Fatal("a voided expense is offered again", got)
	}
}

// B-BR-EMP-821, 824, 828: two people at the same moment.
func TestConcurrentPayableCommandsHappenOnce(t *testing.T) {
	x := payableHTTP(t)
	station, workshop := x.supplier(t, "Posto da Serra"), x.supplier(t, "Oficina Central")
	shared, left, right := x.cost(t, "COMPANY", "5000", true), x.cost(t, "COMPANY", "310", true), x.cost(t, "COMPANY", "420", true)
	pair := func(path string, bodies ...map[string]any) []int {
		t.Helper()
		statuses := make([]int, len(bodies))
		var group sync.WaitGroup
		for i, body := range bodies {
			group.Go(func() {
				for _, status := range x.race(t, map[string]map[string]any{path: body}) {
					statuses[i] = status
				}
			})
		}
		group.Wait()
		slices.Sort(statuses)
		return statuses
	}
	once := []int{200, 409}
	// Two invoices want the same expense.
	if got := pair("/payables/create", owing(t, station, "5310", shared, left), owing(t, workshop, "5420", shared, right)); !slices.Equal(got, once) {
		t.Fatal("one expense in two payables", got)
	}
	if got := x.value(t, `SELECT count(*)||' '||(SELECT count(*) FROM org_payable_lines l WHERE l.org_id=$1 AND l.expense_id=$2) FROM org_payables WHERE org_id=$1`, shared); got != "1 1" {
		t.Fatal("payables of the shared expense", got)
	}
	id := x.value(t, `SELECT payable_id::text FROM org_payables WHERE org_id=$1`)
	owed, err := strconv.ParseInt(x.value(t, `SELECT owed_centavos::text FROM org_payables WHERE org_id=$1`), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	// Two people record the whole payment.
	if got := pair("/payables/"+id+"/pay", x.paying(t, 1, strconv.FormatInt(owed, 10)), x.paying(t, 1, strconv.FormatInt(owed, 10))); !slices.Equal(got, once) {
		t.Fatal("paid twice", got)
	}
	x.owes(t, id, "SETTLED", 2, owed, owed)
	payment := x.value(t, `SELECT id::text FROM org_payable_entries WHERE org_id=$1 AND kind='PAYMENT'`)
	if got := pair("/payables/"+id+"/reverse", x.undoing(t, 2, payment), x.undoing(t, 2, payment)); !slices.Equal(got, once) {
		t.Fatal("reversed twice", got)
	}
	// One pays while the other cancels.
	got := x.race(t, map[string]map[string]any{"/payables/" + id + "/pay": x.paying(t, 3, "100"), "/payables/" + id + "/cancel": x.stopping(t, 3)})
	if got["/payables/"+id+"/pay"]+got["/payables/"+id+"/cancel"] != 200+409 {
		t.Fatal("paid and cancelled", got)
	}
	if bad := x.value(t, `SELECT count(*)::text FROM org_payables WHERE org_id=$1 AND (cancelled AND paid_centavos<>0 OR paid_centavos<0 OR paid_centavos>owed_centavos)`); bad != "0" {
		t.Fatal("broken balances", bad)
	}
	// The same operation sent twice at once is one record.
	free := left
	if owed == 5310 {
		free = right
	}
	amount := x.value(t, `SELECT company_centavos::text FROM org_expenses WHERE org_id=$1 AND id=$2`, free)
	body := owing(t, station, amount, free)
	if got := pair("/payables/create", body, body); !slices.Equal(got, []int{200, 200}) {
		t.Fatal("one operation twice", got)
	}
}

// B-BR-EMP-820..828: the database repeats every limit without the application.
func TestPayableLimitsHoldInTheDatabase(t *testing.T) {
	x := payableHTTP(t)
	station := x.supplier(t, "Posto da Serra")
	a, b, free := x.cost(t, "COMPANY", "5000", true), x.cost(t, "COMPANY", "310", true), x.cost(t, "COMPANY", "290", true)
	waiting, employee := x.cost(t, "COMPANY", "777", false), x.cost(t, "EMPLOYEE", "3250", true)
	id := x.owe(t, station, "5310", a, b)
	pay := x.paying(t, 1, "5000")
	x.ask(t, x.finance, "/payables/"+id+"/pay", pay, 200, "")

	// Each case is one transaction of the runtime role, up to its commit.
	insert := func(action, target, entry string, lines []string, args ...any) error {
		t.Helper()
		operation := onboardingID(t)
		if target == "" {
			target = operation
		}
		return database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash) VALUES($1,$2,$3,$4,'expense.payable',$5,repeat('a',64))`, x.org, operation, x.finance.account, action, target); err != nil {
				t.Fatal(err)
			}
			if entry != "" {
				if _, err := tx.Exec(t.Context(), `INSERT INTO org_payable_entries(org_id,id,payable_id,actor_membership_id,sequence,kind,supplier_id,document_number,line_count,amount_centavos,paid_on,method,note,reversed_id) VALUES($1,$2,$3,$4,`+entry+`)`, append([]any{x.org, operation, target, x.finance.member}, args...)...); err != nil {
					return err
				}
			}
			for i, expense := range lines {
				if _, err := tx.Exec(t.Context(), `INSERT INTO org_payable_lines(org_id,payable_id,position,expense_id) VALUES($1,$2,$3,$4)`, x.org, target, i+1, expense); err != nil {
					return err
				}
			}
			return nil
		})
	}
	const recorded, payment, reversal, cancellation = "expense.payable.recorded", "expense.payable.payment", "expense.payable.reversal", "expense.payable.cancellation"
	const record = `1,'RECORDED',$5,'',$6,NULL,NULL,NULL,'',NULL`
	const paid = `3,'PAYMENT',NULL,NULL,NULL,$5,current_date-$6::int,'PIX','',NULL`
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"record without lines":      {insert(recorded, "", record, nil, station, 1), "without all of its expenses"},
		"record that lacks a line":  {insert(recorded, "", record, []string{free}, station, 2), "without all of its expenses"},
		"a line more than recorded": {insert(recorded, "", record, []string{free, b}, station, 1), "expense unavailable"},
		"expense of another one":    {insert(recorded, "", record, []string{a}, station, 1), "already in a payable"},
		"expense not approved":      {insert(recorded, "", record, []string{waiting}, station, 1), "expense unavailable"},
		"expense of an employee":    {insert(recorded, "", record, []string{employee}, station, 1), "expense unavailable"},
		"unknown supplier":          {insert(recorded, "", record, []string{free}, onboardingID(t), 1), "supplier is not available"},
		"a line added later":        {insert(recorded, id, "", []string{free}), "duplicate key"},
		"above what remains":        {insert(payment, id, paid, nil, 311, 0), "amount, day or payment"},
		"before the expenses":       {insert(payment, id, paid, nil, 1, 40), "amount, day or payment"},
		"in the future":             {insert(payment, id, paid, nil, 1, -3), "amount, day or payment"},
		"another audit event":       {insert(reversal, id, paid, nil, 1, 0), "actor or audit"},
		"an old revision":           {insert(payment, id, `2,'PAYMENT',NULL,NULL,NULL,1,current_date,'PIX','',NULL`, nil), "revision unavailable"},
		"of an unknown payable":     {insert(payment, free, paid, nil, 1, 0), "payable unavailable"},
		"cancelled while paid":      {insert(cancellation, id, `3,'CANCELLATION',NULL,NULL,NULL,NULL,NULL,NULL,'Synthetic',NULL`, nil), "amount, day or payment"},
		"reversal of the record":    {insert(reversal, id, `3,'REVERSAL',NULL,NULL,NULL,1,current_date,'PIX','Synthetic',$3`, nil), "payment unavailable"},
	} {
		if c.err == nil || !strings.Contains(c.err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, c.err, c.want)
		}
	}
	x.owes(t, id, "PARTIALLY_SETTLED", 2, 5310, 5000)
	for _, statement := range []string{`UPDATE org_payable_entries SET note='x'`, `DELETE FROM org_payable_entries`, `UPDATE org_payable_lines SET position=9`, `DELETE FROM org_payable_lines`, `TRUNCATE org_payable_lines`} {
		if _, err := x.f.Admin.Exec(t.Context(), statement); err == nil {
			t.Error("history changed:", statement)
		}
	}
	// Without the company in scope the runtime role sees and writes nothing.
	var visible int
	if err := x.f.Runtime.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM org_payable_entries)+(SELECT count(*) FROM org_payable_lines)+(SELECT count(*) FROM org_payables)+(SELECT count(*) FROM org_company_costs)`).Scan(&visible); err != nil || visible != 0 {
		t.Fatal("rows without a scope", visible, err)
	}
}

// B-BR-EMP-825, 828, 829: order, overdue, totals per supplier, a closed month,
// the closing of the company, another company and a suspended one.
func TestPayablesFollowTheCompany(t *testing.T) {
	x := payableHTTP(t)
	station, workshop := x.supplier(t, "Posto da Serra"), x.supplier(t, "Oficina Central")
	due := func(supplier, amount, day string) string {
		t.Helper()
		body := owing(t, supplier, amount, x.cost(t, "COMPANY", amount, true))
		if day != "" {
			body["due_on"] = day
		}
		return x.says(t, "EnterprisePayableEntryResult", "/payables/create", body)["payable_id"].(string)
	}
	today, err := time.Parse(time.DateOnly, x.today(t))
	if err != nil {
		t.Fatal(err)
	}
	none := due(station, "1000", "")
	late := due(station, "2000", today.AddDate(0, 0, -1).Format(time.DateOnly))
	now := due(workshop, "4000", today.Format(time.DateOnly))
	list := func(body map[string]any, supplier string) (ids []string, page map[string]any) {
		t.Helper()
		cursor := ""
		for range 5 {
			if delete(body, "cursor"); cursor != "" {
				body["cursor"] = cursor
			}
			page = x.says(t, "EnterprisePayablePage", "/payables/list", body)
			for _, raw := range page["items"].([]any) {
				item := raw.(map[string]any)
				ids = append(ids, item["payable_id"].(string))
				if want := map[any]string{station: "3000", workshop: "4000"}[item["supplier_id"]]; item["supplier_open_centavos"] != want || item["overdue"] != (item["payable_id"] == late) {
					t.Fatal("supplier total or overdue", item)
				}
			}
			if cursor = page["next_cursor"].(string); cursor == "" {
				return ids, page
			}
		}
		t.Fatal("endless pages")
		return nil, nil
	}
	ids, page := list(map[string]any{"limit": 1}, "")
	if !slices.Equal(ids, []string{late, now, none}) || page["open_centavos"] != "7000" || page["open_records"] != float64(3) || page["overdue_centavos"] != "2000" || page["overdue_records"] != float64(1) {
		t.Fatal("open payables by due day", ids, page)
	}
	if ids, page = list(map[string]any{"supplier_id": station}, station); !slices.Equal(ids, []string{late, none}) || page["open_centavos"] != "3000" {
		t.Fatal("payables of one supplier", ids, page)
	}
	if ids, _ = list(map[string]any{"history": true, "limit": 2}, ""); !slices.Equal(ids, []string{now, late, none}) {
		t.Fatal("history, newest first", ids)
	}
	open := func() any {
		return x.ask(t, x.owner, "/lifecycle/open-items", map[string]any{}, 200, "")["open_items"].(map[string]any)["open_payables"]
	}
	if got := open(); got != float64(3) {
		t.Fatal("payables that the closing shows", got)
	}
	// An archived supplier keeps its payables; a closed month does not stop a
	// payment, which is a cash fact.
	x.ask(t, x.owner, "/fleet/suppliers/"+workshop+"/archive", advanceCommand(t, 1, nil), 200, "")
	x.ask(t, x.finance, "/finance/periods/"+x.today(t)[:7]+"/close", advanceCommand(t, 1, nil), 200, "")
	x.ask(t, x.finance, "/payables/"+now+"/pay", x.paying(t, 1, "4000"), 200, "")
	x.owes(t, now, "SETTLED", 2, 4000, 4000)
	if got := open(); got != float64(2) {
		t.Fatal("a paid payable is still open for the closing", got)
	}
	other := fuelingAmendsFixture(t)
	if got := matrixCall(t, other.deviceFixtureState, other.router, other.finance, other.base+"/payables/list", map[string]any{"history": true}, 200, "", "", nil); len(got["items"].([]any)) != 0 {
		t.Fatal("payables of another company", got)
	}
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE organizations SET state='SUSPENDED',suspension_reason='SECURITY',revision=revision+1 WHERE org_id=$1`, x.org); err != nil {
		t.Fatal(err)
	}
	x.ask(t, x.finance, "/payables/"+none+"/pay", x.paying(t, 1, "1"), 403, "ORG_SUSPENDED")
	x.ask(t, x.finance, "/payables/"+none+"/cancel", x.stopping(t, 1), 403, "ORG_SUSPENDED")
}

// B-BR-EMP-828: a supplier is nobody's own record, so a substitute of the
// author of an expense records it, and the trail names the delegation.
func TestPayableRecordedByASubstituteNamesTheDelegation(t *testing.T) {
	x := delegationHTTP(t)
	toll := x.directOp(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) { p["payer"] = "COMPANY" })
	if ack := x.signed.dispatch(t, toll, 200); ack.Code() != "" {
		t.Fatal("expense", ack.Result(), ack.Code())
	}
	expense := toll.Snapshot().Entity.ID
	for i, decision := range []string{"OPEN", "APPROVE"} {
		x.ask(t, x.owner, "/expenses/"+expense+"/review/decide", advanceCommand(t, i+1, map[string]any{"decision": decision}), 200, "", "")
	}
	driver := incidentLogin(t, x.syncFixtureState.person, x.router)
	x.sql(t, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'OWNER','ORG',$1,clock_timestamp(),$4,'Synthetic second owner')`, x.org, onboardingID(t), driver.member, x.legalFixtureState.member)
	delegation := x.give(t, driver, x.joao, map[string]any{"role": "FINANCE"})
	station := x.ask(t, x.owner, "/fleet/suppliers/create", advanceCommand(t, 0, map[string]any{"kinds": []string{"STATION"}, "name": "Posto da Serra"}), 201, "", "")["supplier_id"].(string)
	offered := x.ask(t, x.joao, "/payables/expenses/list", map[string]any{}, 200, "", "")["items"].([]any)
	if len(offered) != 1 || offered[0].(map[string]any)["expense_id"] != expense {
		t.Fatal("expenses that the substitute sees", offered)
	}
	body := owing(t, station, offered[0].(map[string]any)["amount_centavos"].(string), expense)
	x.ask(t, x.joao, "/payables/create", body, 200, "", "")
	var actor, used string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT actor_id::text,COALESCE(delegation_id::text,'') FROM org_audit_events WHERE org_id=$1 AND operation_id=$2`, x.org, body["operation_id"]).Scan(&actor, &used); err != nil || actor != x.joao.account || used != delegation {
		t.Fatal("audit attribution", err, actor == x.joao.account, used, delegation)
	}
}
