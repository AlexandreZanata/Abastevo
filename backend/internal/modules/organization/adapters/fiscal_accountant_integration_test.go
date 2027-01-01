//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/exports"
)

const (
	accountantIncome = "/fiscal/accountant/income"
	accountantAgeing = "/fiscal/accountant/ageing"
)

func (x *archiveFixture) income(t *testing.T, p matrixPerson, from, to string) fiscalBody {
	t.Helper()
	return x.valid(t, "EnterpriseFiscalIncomeStatement", x.call(t, p, accountantIncome, fiscalBody{"from": from, "to": to}, 200, "", ""))
}

// ageing returns the answer and each side as centavos by bucket.
func (x *archiveFixture) ageing(t *testing.T, p matrixPerson) (fiscalBody, map[string]map[string]int64) {
	t.Helper()
	got := x.valid(t, "EnterpriseFiscalAgeing", x.call(t, p, accountantAgeing, fiscalBody{}, 200, "", ""))
	sides := map[string]map[string]int64{}
	for direction, name := range map[string]string{"IN": "receivable", "OUT": "payable"} {
		side, buckets, sum := got[name].(fiscalBody), map[string]int64{}, int64(0)
		for _, raw := range side["buckets"].([]any) {
			b := raw.(fiscalBody)
			amount := accountantCents(t, b["amount_centavos"])
			buckets[b["bucket"].(string)] = amount
			sum += amount
		}
		if len(buckets) != 6 || sum != accountantCents(t, side["total_centavos"]) {
			t.Fatal("the buckets are not the open balance", side)
		}
		buckets["TOTAL"] = sum
		sides[direction] = buckets
	}
	return got, sides
}

func accountantCents(t *testing.T, raw any) int64 {
	t.Helper()
	text, _ := raw.(string)
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		t.Fatal("not an exact amount", raw)
	}
	return v
}

// table opens a list package and returns its rows by column name.
func table(t *testing.T, raw []byte) (rows []map[string]string, manifest fiscalBody) {
	t.Helper()
	pack, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(pack.File) != 2 {
		t.Fatal("list package", err)
	}
	var csvName string
	for _, f := range pack.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "manifest.json" {
			if err := json.Unmarshal(body, &manifest); err != nil {
				t.Fatal(err)
			}
			continue
		}
		csvName = f.Name
		lines, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\ufeff")))).ReadAll()
		if err != nil || len(lines) == 0 {
			t.Fatal(err)
		}
		rows = []map[string]string{}
		for _, line := range lines[1:] {
			row := map[string]string{}
			for i, name := range lines[0] {
				row[name] = line[i]
			}
			rows = append(rows, row)
		}
	}
	kind, _ := manifest["kind"].(string)
	basis, _ := manifest["content_basis"].(string)
	if csvName != "fiscal_company_"+strings.TrimPrefix(kind, "fiscal.") || !strings.Contains(basis, "all establishments of the company") {
		t.Fatal("company scope missing from the CSV name or manifest", csvName, basis)
	}
	return rows, manifest
}

func (x *archiveFixture) list4(t *testing.T, p matrixPerson, kind string, parameters fiscalBody) ([]map[string]string, fiscalBody) {
	t.Helper()
	state, raw := x.deliver(t, p, x.request(t, p, kind, parameters))
	if state != "READY" {
		t.Fatal(kind, state)
	}
	return table(t, raw)
}

func sumOf(t *testing.T, rows []map[string]string, column string, keep func(map[string]string) bool) (sum int64) {
	t.Helper()
	for _, row := range rows {
		if keep(row) {
			sum += accountantCents(t, row[column])
		}
	}
	return sum
}

// accountantBooks posts four months of synthetic facts through the company API
// and moves them to their months.
type accountantBooks struct {
	months   [4]string // the oldest first
	today    time.Time
	returned string
}

func (x *archiveFixture) books(t *testing.T) accountantBooks {
	t.Helper()
	_, day := x.fiscalMonth(t)
	today, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	b := accountantBooks{today: today}
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := range b.months {
		b.months[i] = first.AddDate(0, i-3, 0).Format("2006-01")
	}
	const sku = "BOOK-1"
	buy := x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 10000, "amount_centavos": 10000})
	sale := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 4000, "amount_centavos": 9000})
	back := x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 3000})
	statementFlow(t, x.splitFixture, back, "SETTLE", "", "SYNTHETIC-7001", 3000, 1)
	service := x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 5000})
	wrong := x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 700})
	rent := x.fiscalEntry(t, fiscalBody{"kind": "EXPENSE", "amount_centavos": 1200, "expense_category": "RENT"})
	x.fiscalEntry(t, fiscalBody{"kind": "OPENING_RECEIVABLE", "amount_centavos": 800})
	owed := x.fiscalEntry(t, fiscalBody{"kind": "OPENING_PAYABLE", "amount_centavos": 300})
	x.fiscalEntry(t, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 50000})

	b.returned = x.fiscalEntry(t, fiscalBody{"kind": "RETURN", "original_id": back})
	undone := x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": wrong})
	x.fiscalEntry(t, fiscalBody{"kind": "WITHDRAWAL", "sku": sku, "unit": "UN", "quantity_milli": 500})
	stock := x.fiscalStock(t, sku)
	x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": -1000, "expected_revision": stock["revision"]})

	// Due dates around today, with one payment that covers the oldest part and
	// half of the next one.
	due := func(days int) string { return today.AddDate(0, 0, days).Format(time.DateOnly) }
	plan := func(entry string, revision int, parts ...[2]int) {
		t.Helper()
		rows := []any{}
		for _, p := range parts {
			rows = append(rows, fiscalBody{"due_date": due(p[0]), "amount_centavos": p[1]})
		}
		x.call(t, x.finance, "/fiscal/cash/schedule", fiscalCommand(t, fiscalBody{"entry_id": entry, "revision": revision, "schedule_revision": 0, "installments": rows}), 200, "", "")
	}
	plan(sale, 1, [2]int{-91, 1000}, [2]int{-90, 1000}, [2]int{-60, 1500}, [2]int{-30, 1500}, [2]int{0, 2000}, [2]int{31, 2000})
	statementFlow(t, x.splitFixture, sale, "SETTLE", "", "SYNTHETIC-7002", 1500, 1)
	plan(service, 1, [2]int{-1, 5000})
	statementFlow(t, x.splitFixture, service, "SETTLE", "", "SYNTHETIC-7003", 5000, 1)
	plan(rent, 1, [2]int{-31, 1200})
	statementFlow(t, x.splitFixture, rent, "SETTLE", "", "SYNTHETIC-7004", 200, 1)
	plan(owed, 1, [2]int{-61, 300})

	at := func(month int, day string) string { return b.months[month] + "-" + day + " 10:00:00" }
	cashMovementDates(t, x.splitFixture, map[string]string{buy: at(0, "02"), sale: at(0, "03"), back: at(1, "28"), wrong: at(1, "05"), service: at(2, "10"), undone: at(2, "11")}, nil)
	return b
}

// B-BR-FIS-256 to 259. The screen, the files and the journal show the same
// centavos at one cutoff, and a later fact does not reach an earlier file.
func TestFiscalAccountantFiguresAgree(t *testing.T) {
	x := newExportFixture(t)
	b := x.books(t)
	from, to := b.months[0], b.months[3]
	statement := x.income(t, x.owner, from, to)
	columns := []string{"gross_revenue_centavos", "returned_centavos", "reversed_centavos", "revenue_centavos", "cost_centavos", "gross_profit_centavos",
		"expense_centavos", "adjustment_centavos", "result_centavos"}
	sums := map[string]int64{}
	months := statement["months"].([]any)
	if len(months) != 4 {
		t.Fatal("months", months)
	}
	for i, raw := range months {
		m := raw.(fiscalBody)
		if m["month"] != b.months[i] {
			t.Fatal("month order", m)
		}
		report := x.valid(t, "EnterpriseFiscalReport", x.call(t, x.owner, "/fiscal/report/read", fiscalBody{"month": b.months[i]}, 200, "", ""))
		wantFields(t, m, fiscalBody{"revenue_centavos": report["revenue_centavos"], "cost_centavos": report["cost_centavos"], "expense_centavos": report["expense_centavos"],
			"adjustment_centavos": report["adjustment_centavos"], "result_centavos": report["result_centavos"], "entries": report["entries"]})
		for _, c := range columns {
			sums[c] += accountantCents(t, m[c])
		}
	}
	total := statement["total"].(fiscalBody)
	for _, c := range columns {
		if sums[c] != accountantCents(t, total[c]) {
			t.Fatal("the total is not the sum of the months", c)
		}
	}
	// Typed by hand: 9000 + 3000 + 5000 + 700 sold, 3000 came back and 700 was
	// a mistake. The pool cost 1.00 a unit when the goods left.
	wantFields(t, total, fiscalBody{"gross_revenue_centavos": "17700", "returned_centavos": "3000", "reversed_centavos": "700", "revenue_centavos": "14000",
		"cost_centavos": "4000", "gross_profit_centavos": "10000", "expense_centavos": "1700"})
	wantFields(t, months[1].(fiscalBody), fiscalBody{"gross_revenue_centavos": "3700", "returned_centavos": "0"})
	wantFields(t, months[3].(fiscalBody), fiscalBody{"gross_revenue_centavos": "0", "returned_centavos": "3000", "revenue_centavos": "-3000", "cost_centavos": "-1000"})
	if one := x.income(t, x.finance, to, to); len(one["months"].([]any)) != 1 || one["as_of"] != statement["as_of"] {
		t.Fatal("one month", one)
	}

	// 9000 - 1500 paid: the first part is closed and half of the second.
	got, sides := x.ageing(t, x.finance)
	if got["today"] != b.today.Format(time.DateOnly) || got["as_of"] != statement["as_of"] {
		t.Fatal("cutoff", got["today"], got["as_of"], statement["as_of"])
	}
	want := map[string]map[string]int64{
		"IN": {"NOT_DUE": 4000, "DAYS_1_30": 1500, "DAYS_31_60": 1500, "DAYS_61_90": 500, "OVER_90": 0, "UNDATED": 800, "TOTAL": 8300},
		// The corrected purchase, the refund of the return and the two plans.
		"OUT": {"NOT_DUE": 0, "DAYS_1_30": 0, "DAYS_31_60": 1000, "DAYS_61_90": 300, "OVER_90": 0, "UNDATED": 12000, "TOTAL": 13300},
	}
	for direction, buckets := range want {
		for bucket, amount := range buckets {
			if sides[direction][bucket] != amount {
				t.Fatalf("%s %s: want %d, got %d", direction, bucket, amount, sides[direction][bucket])
			}
		}
	}
	agenda := func(period string) (in, out int64) {
		t.Helper()
		v := x.call(t, x.finance, fiscalAgenda, fiscalBody{"period": period}, 200, "", "")
		return accountantCents(t, v["receivable_centavos"]), accountantCents(t, v["payable_centavos"])
	}
	overdue := func(side map[string]int64) int64 {
		return side["DAYS_1_30"] + side["DAYS_31_60"] + side["DAYS_61_90"] + side["OVER_90"]
	}
	if in, out := agenda("OVERDUE"); in != overdue(sides["IN"]) || out != overdue(sides["OUT"]) {
		t.Fatal("the agenda shows another overdue balance", in, out)
	}
	if in, out := agenda("UNDATED"); in != sides["IN"]["UNDATED"] || out != sides["OUT"]["UNDATED"] {
		t.Fatal("the agenda shows another undated balance", in, out)
	}
	var receivable, payable int64
	for _, month := range b.months {
		v := x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", "")
		receivable += accountantCents(t, v["receivable_centavos"])
		payable += accountantCents(t, v["payable_centavos"])
	}
	if receivable != sides["IN"]["TOTAL"] || payable != sides["OUT"]["TOTAL"] {
		t.Fatal("the accounts show another open balance", receivable, payable)
	}

	// A fact recorded after the request does not reach the file.
	period := fiscalBody{"from": from, "to": to}
	early := x.request(t, x.finance, exports.EntryListKind, period)
	late := x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 111})
	state, raw := x.deliver(t, x.finance, early)
	if state != "READY" {
		t.Fatal("entries", state)
	}
	entries, manifest := table(t, raw)
	if slices.ContainsFunc(entries, func(r map[string]string) bool { return r["entry_id"] == late || r["kind"] == "OPENING_CASH" }) {
		t.Fatal("the list holds a later fact or the cash balance")
	}
	if manifest["read_permission"] != "fiscal.ledger.read" || manifest["row_count"] != float64(len(entries)) || bytes.Contains(raw, []byte("actor_membership")) {
		t.Fatal("manifest", manifest)
	}
	for i, rawMonth := range months {
		m := rawMonth.(fiscalBody)
		inMonth := func(kinds ...string) func(map[string]string) bool {
			return func(r map[string]string) bool {
				return r["reporting_day"][:7] == b.months[i] && (len(kinds) == 0 || slices.Contains(kinds, r["kind"]))
			}
		}
		for c, sum := range map[string]int64{
			"gross_revenue_centavos": sumOf(t, entries, "revenue", inMonth("SALE", "SERVICE")), "returned_centavos": -sumOf(t, entries, "revenue", inMonth("RETURN")),
			"reversed_centavos": -sumOf(t, entries, "revenue", inMonth("REVERSAL")), "cost_centavos": sumOf(t, entries, "cost", inMonth()),
			"expense_centavos": sumOf(t, entries, "expense", inMonth()), "adjustment_centavos": sumOf(t, entries, "adjustment", inMonth()),
		} {
			if accountantCents(t, m[c]) != sum {
				t.Fatal("the entries give another figure", b.months[i], c, sum)
			}
		}
	}

	// With the late fact, the files equal the screen again.
	statement = x.income(t, x.owner, from, to)
	rows, _ := x.list4(t, x.finance, exports.IncomeKind, period)
	for i, raw := range statement["months"].([]any) {
		for _, c := range columns {
			if rows[i]["month"] != b.months[i] || rows[i][c[:len(c)-len("_centavos")]] != raw.(fiscalBody)[c] {
				t.Fatal("the file shows another statement", c, rows[i])
			}
		}
	}
	_, sides = x.ageing(t, x.owner)
	parts, manifest := x.list4(t, x.finance, exports.OpenBalanceKind, fiscalBody{})
	for direction, buckets := range sides {
		for bucket, amount := range buckets {
			if sum := sumOf(t, parts, "open_amount", func(r map[string]string) bool {
				return r["direction"] == direction && (bucket == "TOTAL" || r["bucket"] == bucket)
			}); sum != amount {
				t.Fatal("the file shows another open balance", direction, bucket, sum, amount)
			}
		}
	}
	for _, r := range parts {
		if (r["due_on"] == "") != (r["bucket"] == "UNDATED") || (r["days_overdue"] == "") != (r["due_on"] == "") || r["entry_id"] == b.returned {
			t.Fatal("open part", r)
		}
	}
	if manifest["organization_id"] != x.scope.OrgID().String() {
		t.Fatal("manifest", manifest)
	}
	flows, _ := x.list4(t, x.owner, exports.CashListKind, fiscalBody{"from": to, "to": to})
	moved := x.call(t, x.finance, fiscalCashMovementsPath, fiscalBody{"month": to}, 200, "", "")
	for direction, field := range map[string]string{"IN": "inflow_centavos", "OUT": "outflow_centavos"} {
		if sum := sumOf(t, flows, "amount", func(r map[string]string) bool { return r["direction"] == direction }); sum == 0 || sum != accountantCents(t, moved[field]) {
			t.Fatal("the file shows another cash flow", direction, sum)
		}
	}
}

// B-BR-FIS-250 and 256. A figure of the journal needs its reading right, one
// that shows cash needs the finance right too, and nothing crosses companies.
func TestFiscalAccountantRights(t *testing.T) {
	x := newExportFixture(t)
	x.fiscalEntry(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 900})
	month, _ := x.fiscalMonth(t)
	period := fiscalBody{"from": month, "to": month}
	admin, auditor := x.as(t, "ADMIN", "ORG"), x.as(t, "AUDITOR", "ORG")
	x.income(t, admin, month, month)
	x.call(t, admin, accountantAgeing, fiscalBody{}, 403, "FORBIDDEN", "fin.payment.record")
	x.call(t, auditor, accountantIncome, period, 403, "FORBIDDEN", "fiscal.ledger.read")
	x.call(t, auditor, accountantAgeing, fiscalBody{}, 403, "FORBIDDEN", "fin.payment.record")
	refuse := func(p matrixPerson, kind string, parameters fiscalBody, status int, code, permission string) {
		t.Helper()
		x.call(t, p, exportsPath+"/request", exportOf(t, kind, parameters), status, code, permission)
	}
	for kind, parameters := range map[string]fiscalBody{exports.EntryListKind: period, exports.IncomeKind: period, exports.OpenBalanceKind: {}, exports.CashListKind: period} {
		refuse(auditor, kind, parameters, 403, "FORBIDDEN", "rpt.export.run")
		refuse(x.owner, kind, fiscalBody{"from": month}, 422, "VALIDATION_FAILED", "")
		refuse(x.owner, kind, fiscalBody{"from": month, "to": month, "org_id": x.scope.OrgID().String()}, 422, "VALIDATION_FAILED", "")
		if kind == exports.OpenBalanceKind || kind == exports.CashListKind {
			refuse(admin, kind, parameters, 403, "FORBIDDEN", "fin.payment.record")
		}
	}
	for _, bad := range []fiscalBody{{"from": "2026-02", "to": "2026-01"}, {"from": "2025-12", "to": "2026-12"}, {"from": "1999-12", "to": "2000-01"}, {"from": "2026-1", "to": "2026-01"}} {
		x.call(t, x.owner, accountantIncome, bad, 422, "VALIDATION_FAILED", "")
	}
	for path, bodies := range map[string][]fiscalBody{
		accountantIncome: {nil, {}, {"from": month}, {"from": month, "to": nil}, {"from": month, "to": month, "org_id": "x"}, at(onboardingID(t), period)},
		accountantAgeing: {nil, {"month": month}, {"org_id": x.scope.OrgID().String()}, at(onboardingID(t), fiscalBody{})},
	} {
		for _, bad := range bodies {
			if code := x.post(t, x.owner, path, bad)(); code != 400 {
				t.Fatal("malformed body accepted", path, bad, code)
			}
		}
	}

	// The right ended between the request and the build.
	lost := x.request(t, x.finance, exports.OpenBalanceKind, fiscalBody{})
	matrixAssign(t, x.deviceFixtureState, x.finance, "FINANCE", "ORG", "NONE")
	x.build(t)
	if state, failure := exportState(t, x.deviceFixtureState, lost); state != "FAILED" || failure != "EXPORT_RIGHTS_LOST" {
		t.Fatal("a file was built without the right", state, failure)
	}

	other := *x
	other.splitFixture = secondCheckoutCompany(t, x.splitFixture)
	if empty := other.income(t, other.owner, month, month); empty["total"].(fiscalBody)["gross_revenue_centavos"] != "0" || empty["as_of"] != "1970-01-01T00:00:00Z" {
		t.Fatal("another company sees the figures", empty)
	}
	if _, sides := other.ageing(t, other.owner); sides["IN"]["TOTAL"] != 0 || sides["OUT"]["TOTAL"] != 0 {
		t.Fatal("another company sees the balance", sides)
	}
	for _, kind := range []string{exports.EntryListKind, exports.OpenBalanceKind} {
		parameters := period
		if kind == exports.OpenBalanceKind {
			parameters = fiscalBody{}
		}
		if rows, _ := other.list4(t, other.owner, kind, parameters); len(rows) != 0 {
			t.Fatal("another company takes the facts", kind, rows)
		}
	}

	// B-BR-FIS-190: a closed Fiscal has neither the screen nor the files.
	closed := x.options
	closed.Fiscal = false
	x.mount(t, closed)
	for path, body := range map[string]fiscalBody{accountantIncome: period, accountantAgeing: {}} {
		if code := x.post(t, x.owner, path, body)(); code != 404 {
			t.Fatal("a closed Fiscal still answers", path, code)
		}
	}
	refuse(x.owner, exports.EntryListKind, period, 422, "EXPORT_FORMAT_UNAVAILABLE", "")
}

// Reads during postings never mix two states: at one cutoff, unpaid services
// owe exactly what the statement sold.
func TestFiscalAccountantReadsDuringPostings(t *testing.T) {
	x := newExportFixture(t)
	month, _ := x.fiscalMonth(t)
	const posts = 24
	send := make([]func() int, posts)
	for i := range send {
		send[i] = x.post(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "SERVICE", "amount_centavos": 100 + i}))
	}
	done := make(chan bool, 1)
	go func() {
		ok := true
		for _, post := range send {
			ok = post() == 200 && ok
		}
		done <- ok
	}()
	sold, owed := map[any]int64{}, map[any]int64{}
	for running := true; running; {
		select {
		case ok := <-done:
			if !ok {
				t.Fatal("a posting failed")
			}
			running = false
		default:
		}
		statement := x.income(t, x.owner, month, month)
		sold[statement["as_of"]] = accountantCents(t, statement["total"].(fiscalBody)["gross_revenue_centavos"])
		got, sides := x.ageing(t, x.owner)
		owed[got["as_of"]] = sides["IN"]["TOTAL"]
	}
	shared := 0
	for at, amount := range sold {
		if other, both := owed[at]; both {
			shared++
			if other != amount {
				t.Fatal("one cutoff shows two states", at, amount, other)
			}
		}
	}
	if final := int64(posts*100 + posts*(posts-1)/2); shared == 0 || !slices.Contains(slices.Collect(maps.Values(owed)), final) {
		t.Fatal("the last state is missing", shared, final)
	}
}
