//go:build integration

package adapters_test

import (
	"fmt"
	"maps"
	"strconv"
	"testing"
	"time"
)

const (
	fiscalPlaces  = "/fiscal/establishments/read"
	fiscalDefault = "/fiscal/establishments/default"
	fiscalReport  = "/fiscal/report/read"
	fiscalStock   = "/fiscal/stock/read"
	fiscalRead    = "/fiscal/overview/read"
)

// at returns the fields with the establishment they are for.
func at(place string, fields fiscalBody) fiscalBody {
	out := maps.Clone(fields)
	if place != "" {
		out["establishment_id"] = place
	}
	return out
}

func (x splitFixture) branch(t *testing.T, entity, cnpj string) string {
	t.Helper()
	return x.call(t, x.owner, "/legal-entities/"+entity+"/establishments/create", fiscalBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1,
		"cnpj": cnpj, "declared_role": "BRANCH", "municipality_code": "5107925"}, 201, "", "")["establishment_id"].(string)
}

// twoPlaces declares a head office, which becomes the default, and a branch.
func twoPlaces(t *testing.T, x splitFixture) (entity, home, branch string) {
	t.Helper()
	entity, home = previewCompany(t, x)
	branch = x.branch(t, entity, previewBranch)
	x.call(t, x.owner, fiscalDefault, fiscalCommand(t, fiscalBody{"establishment_id": home}), 200, "", "")
	return entity, home, branch
}

func (x splitFixture) places(t *testing.T, p matrixPerson) fiscalBody {
	t.Helper()
	return x.valid(t, "EnterpriseFiscalEstablishments", x.call(t, p, fiscalPlaces, fiscalBody{}, 200, "", ""))
}

func (x splitFixture) stockAt(t *testing.T, place, sku string, quantity, value int) int {
	t.Helper()
	item := x.valid(t, "EnterpriseFiscalItem", x.call(t, x.owner, fiscalStock, at(place, fiscalBody{"sku": sku}), 200, "", ""))
	wantFields(t, item, fiscalBody{"quantity_milli": float64(quantity), "value_centavos": float64(value)})
	return int(item["revision"].(float64))
}

func move(from, to, sku string, quantity, revision int) fiscalBody {
	return fiscalBody{"kind": "TRANSFER", "establishment_id": from, "destination_id": to, "sku": sku, "quantity_milli": quantity, "expected_revision": revision}
}

func centavos(t *testing.T, body fiscalBody, key string) int {
	t.Helper()
	n, err := strconv.Atoi(body[key].(string))
	if err != nil {
		t.Fatal(key)
	}
	return n
}

// BUC-FIS-201 and 202. A company with one establishment sends nothing new.
// The second one asks for a choice, and the choice is made once.
func TestFiscalDefaultEstablishment(t *testing.T) {
	x := expenseSplitFixture(t)
	buy := fiscalBody{"kind": "PURCHASE", "sku": "FILTER", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 500}
	x.fiscalEntry(t, buy) // No declaration at all.
	if v := x.places(t, x.owner); len(v["establishments"].([]any)) != 0 || v["required"] != false || v["default_required"] != false || v["company"] != true {
		t.Fatal("establishments of a company without any", v)
	}
	entity, home := previewCompany(t, x)
	x.stockAt(t, "", "FILTER", 1000, 500)
	x.stockAt(t, home, "FILTER", 1000, 500)
	branch := x.branch(t, entity, previewBranch)

	// Two and no choice yet. No read or write guesses.
	if v := x.places(t, x.finance); len(v["establishments"].([]any)) != 2 || v["required"] != true || v["default_required"] != true {
		t.Fatal("an undecided company", v)
	}
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, buy), 409, "ESTABLISHMENT_REQUIRED", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(branch, buy)), 409, "ESTABLISHMENT_DEFAULT_REQUIRED", "")
	x.call(t, x.owner, fiscalStock, fiscalBody{"sku": "FILTER"}, 409, "ESTABLISHMENT_REQUIRED", "")
	x.call(t, x.owner, fiscalStock, at(home, fiscalBody{"sku": "FILTER"}), 409, "ESTABLISHMENT_DEFAULT_REQUIRED", "")
	month, _ := x.fiscalMonth(t)
	x.valid(t, "EnterpriseFiscalReport", x.call(t, x.owner, fiscalReport, at("ALL", fiscalBody{"month": month}), 200, "", ""))

	choice := fiscalCommand(t, fiscalBody{"establishment_id": home})
	x.call(t, x.as(t, "DRIVER", "ORG"), fiscalDefault, choice, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, x.owner, fiscalDefault, fiscalCommand(t, fiscalBody{"establishment_id": onboardingID(t)}), 404, "NOT_FOUND", "")
	x.call(t, x.owner, fiscalDefault, fiscalCommand(t, fiscalBody{"establishment_id": "ALL"}), 422, "VALIDATION_FAILED", "")
	for _, replayed := range []bool{false, true} {
		if x.call(t, x.owner, fiscalDefault, choice, 200, "", "")["replayed"] != replayed {
			t.Fatal("choice receipt")
		}
	}
	x.call(t, x.owner, fiscalDefault, fiscalCommand(t, fiscalBody{"establishment_id": branch}), 409, "CONFLICT", "")
	x.stockAt(t, home, "FILTER", 1000, 500)
	x.call(t, x.owner, fiscalStock, at(branch, fiscalBody{"sku": "FILTER"}), 404, "NOT_FOUND", "")

	// One establishment: the first posting records the meaning by itself, so
	// a branch declared later never asks for the choice.
	y := secondCheckoutCompany(t, x)
	y.finance = y.as(t, "FINANCE", "ORG")
	entity, home = previewCompany(t, y)
	y.fiscalEntry(t, buy)
	branch = y.branch(t, entity, previewBranch)
	v := y.places(t, y.owner)
	first := v["establishments"].([]any)[0].(fiscalBody)
	if v["default_required"] != false || v["required"] != true || first["establishment_id"] != home || first["default"] != true || first["cnpj_suffix"] != "000101" {
		t.Fatal("the first posting did not record its establishment", v)
	}
	y.call(t, y.owner, fiscalPost, fiscalCommand(t, at(branch, buy)), 200, "", "")
	// Another company never sees or names them.
	x.call(t, x.owner, fiscalStock, at(branch, fiscalBody{"sku": "FILTER"}), 404, "NOT_FOUND", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(branch, buy)), 404, "NOT_FOUND", "")
}

// BUC-FIS-203 and 204. Two establishments share nothing, and the company is
// exactly their sum.
func TestFiscalSeparateEstablishments(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	month, day := x.fiscalMonth(t)
	const sku = "FILTER"
	for i, place := range []string{home, branch} {
		n := i + 1
		x.fiscalEntry(t, at(place, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 1000 * n}))
		x.fiscalEntry(t, at(place, fiscalBody{"kind": "OPENING", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 600 * n}))
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(place, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 1})), 409, "OPENING_UNAVAILABLE", "")
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(place, fiscalBody{"kind": "OPENING", "sku": sku, "unit": "UN", "quantity_milli": 1, "amount_centavos": 1})), 409, "OPENING_UNAVAILABLE", "")
		buy := x.fiscalEntry(t, at(place, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 1000 * n}))
		sale := x.fiscalEntry(t, at(place, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 5000 * n}))
		x.fiscalEntry(t, at(place, fiscalBody{"kind": "EXPENSE", "amount_centavos": 70 * n}))
		x.fiscalCash(t, 200, "", fiscalBody{"kind": "SETTLE", "entry_id": sale, "revision": 1, "amount_centavos": 4000 * n, "method": "PIX", "reference": fmt.Sprintf("SYNTHETIC-203%d", n)})
		x.fiscalCash(t, 200, "", fiscalBody{"kind": "SETTLE", "entry_id": buy, "revision": 1, "amount_centavos": 300 * n, "method": "PIX", "reference": fmt.Sprintf("SYNTHETIC-204%d", n)})
		x.call(t, x.finance, "/fiscal/cash/schedule", fiscalCommand(t, fiscalBody{"entry_id": sale, "revision": 2, "schedule_revision": 0,
			"installments": []fiscalBody{{"due_date": day, "amount_centavos": 5000 * n}}}), 200, "", "")
		x.call(t, x.finance, "/fiscal/drafts/create", fiscalCommand(t, fiscalBody{"sale_id": sale, "model": "55"}), 200, "", "")
	}
	// One average cost each: 1600 and 3200 for 4000, then 1000 sold.
	x.stockAt(t, home, sku, 3000, 1200)
	x.stockAt(t, branch, sku, 3000, 2400)
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(home, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 3001, "amount_centavos": 1})), 409, "STOCK_INSUFFICIENT", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(branch, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "KG", "quantity_milli": 1, "amount_centavos": 1})), 422, "STOCK_PRODUCT_MISMATCH", "")

	read := func(p matrixPerson, path, schema, place string, fields fiscalBody) fiscalBody {
		t.Helper()
		return x.valid(t, schema, x.call(t, p, path, at(place, fields), 200, "", ""))
	}
	for _, c := range []struct {
		path, schema string
		fields       fiscalBody
		sums, counts []string
	}{
		{fiscalReport, "EnterpriseFiscalReport", fiscalBody{"month": month, "include_expenses": true},
			[]string{"revenue_centavos", "cost_centavos", "expense_centavos", "adjustment_centavos", "result_centavos"}, []string{"entries", "sales", "open_drafts"}},
		{fiscalCashRead, "EnterpriseFiscalCashOverview", fiscalBody{"month": month},
			[]string{"receivable_centavos", "payable_centavos", "inflow_centavos", "outflow_centavos", "net_centavos"}, []string{"unmatched"}},
		{"/fiscal/cash/movements", "EnterpriseFiscalCashMovements", fiscalBody{"month": month},
			[]string{"inflow_centavos", "outflow_centavos", "net_centavos"}, []string{"unmatched"}},
		{fiscalAgenda, "EnterpriseFiscalCashAgenda", fiscalBody{"period": month}, []string{"receivable_centavos", "payable_centavos"}, nil},
	} {
		x.call(t, x.finance, c.path, c.fields, 409, "ESTABLISHMENT_REQUIRED", "")
		x.call(t, x.finance, c.path, at(onboardingID(t), c.fields), 404, "NOT_FOUND", "")
		a, b := read(x.finance, c.path, c.schema, home, c.fields), read(x.finance, c.path, c.schema, branch, c.fields)
		all := read(x.finance, c.path, c.schema, "ALL", c.fields)
		moved := false
		for _, key := range c.sums {
			one, two, sum := centavos(t, a, key), centavos(t, b, key), centavos(t, all, key)
			if two != 2*one || sum != one+two {
				t.Fatalf("%s %s: %d + %d is not %d", c.path, key, one, two, sum)
			}
			moved = moved || sum != 0
		}
		for _, key := range c.counts {
			if a[key].(float64)+b[key].(float64) != all[key].(float64) || a[key] != b[key] || a[key] == 0.0 {
				t.Fatalf("%s %s: %v and %v against %v", c.path, key, a[key], b[key], all[key])
			}
		}
		if items, ok := all["items"].([]any); !moved || ok && len(items) != len(a["items"].([]any))+len(b["items"].([]any)) {
			t.Fatal("an empty or short sum", c.path)
		}
	}
	// B-BR-FIS-138. The balance of the company names each part.
	balance := func(place string) fiscalBody {
		return read(x.finance, fiscalCashRead, "EnterpriseFiscalCashOverview", place, fiscalBody{"month": month})
	}
	wantFields(t, balance(home)["balance"].(fiscalBody), fiscalBody{"opening_centavos": 1000.0, "closing_centavos": "4700"})
	all := balance("ALL")["balances"].(fiscalBody)
	if rows := all["items"].([]any); len(rows) != 2 || all["closing_centavos"] != strconv.Itoa(4700+9400) || rows[0].(fiscalBody)["establishment_id"] == rows[1].(fiscalBody)["establishment_id"] {
		t.Fatal("balances of the company", all)
	}
	for place, amount := range map[string]float64{home: 5000, branch: 10000} {
		v := read(x.owner, fiscalRead, "EnterpriseFiscalOverview", place, fiscalBody{})
		if len(v["items"].([]any)) != 1 || len(v["drafts"].([]any)) != 1 || len(v["entries"].([]any)) != 4 {
			t.Fatal("overview of one establishment", len(v["items"].([]any)), len(v["drafts"].([]any)), len(v["entries"].([]any)))
		}
		found := false
		for _, e := range v["entries"].([]any) {
			found = found || e.(fiscalBody)["revenue_centavos"] == amount
		}
		if !found {
			t.Fatal("sale of another establishment")
		}
	}
	x.call(t, x.owner, fiscalRead, at("ALL", fiscalBody{}), 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, fiscalStock, at("ALL", fiscalBody{"sku": sku}), 422, "VALIDATION_FAILED", "")

	// A follow-up takes the establishment of its record and refuses another.
	sold := x.fiscalEntry(t, at(branch, fiscalBody{"kind": "SERVICE", "amount_centavos": 90}))
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(home, fiscalBody{"kind": "RETURN", "original_id": sold})), 404, "NOT_FOUND", "")
	x.fiscalEntry(t, fiscalBody{"kind": "RETURN", "original_id": sold})
	// The company has one bank account, so a reference stays unique in it.
	bill := x.fiscalEntry(t, at(branch, fiscalBody{"kind": "EXPENSE", "amount_centavos": 300}))
	x.fiscalCash(t, 409, "BANK_REFERENCE_IN_USE", fiscalBody{"kind": "SETTLE", "entry_id": bill, "revision": 1, "amount_centavos": 300, "method": "PIX", "reference": "SYNTHETIC-2041"})
	line := []fiscalBody{{"reference": "SYNTHETIC-2042", "direction": "OUT", "amount_centavos": 600}}
	const compare = "/fiscal/cash/compare"
	for place, want := range map[string]string{home: "UNRESOLVED", branch: "READY", "ALL": "READY"} {
		v := read(x.finance, compare, "EnterpriseFiscalCashCompare", place, fiscalBody{"lines": line})
		if v["items"].([]any)[0].(fiscalBody)["status"] != want {
			t.Fatal("statement line of another establishment", place)
		}
	}
	x.call(t, x.finance, compare, fiscalBody{"lines": line}, 409, "ESTABLISHMENT_REQUIRED", "")
}

// BUC-FIS-205 and 206. Stock moves at cost, nothing else changes, and both
// sides are undone together or not at all.
func TestFiscalTransferBetweenEstablishments(t *testing.T) {
	x := expenseSplitFixture(t)
	entity, home, branch := twoPlaces(t, x)
	month, _ := x.fiscalMonth(t)
	const sku = "OIL"
	x.fiscalEntry(t, at(home, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "L", "quantity_milli": 3000, "amount_centavos": 1000}))
	result := func(place string) fiscalBody {
		v := x.valid(t, "EnterpriseFiscalReport", x.call(t, x.finance, fiscalReport, at(place, fiscalBody{"month": month}), 200, "", ""))
		delete(v, "entries")
		return v
	}
	before := []fiscalBody{result(home), result(branch), result("ALL")}

	order := fiscalCommand(t, move(home, branch, sku, 1000, 1))
	for _, replayed := range []bool{false, true} {
		if x.call(t, x.finance, fiscalPost, order, 200, "", "")["replayed"] != replayed {
			t.Fatal("transfer receipt")
		}
	}
	changed := maps.Clone(order)
	changed["quantity_milli"] = 999
	x.call(t, x.finance, fiscalPost, changed, 409, "OPERATION_ID_REUSED", "")
	x.stockAt(t, home, sku, 2000, 667)
	x.stockAt(t, branch, sku, 1000, 333)
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, move(home, branch, sku, 1000, 1)), 409, "STOCK_CHANGED", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, move(home, branch, sku, 2001, 2)), 409, "STOCK_INSUFFICIENT", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, move(home, home, sku, 1, 2)), 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, move(home, onboardingID(t), sku, 1, 2)), 404, "NOT_FOUND", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, move(home, branch, "ABSENT", 1, 1)), 404, "NOT_FOUND", "")
	// Emptying the origin leaves no cent behind.
	last := x.fiscalEntry(t, move(home, branch, sku, 2000, 2))
	x.stockAt(t, home, sku, 0, 0)
	x.stockAt(t, branch, sku, 3000, 1000)
	for i, place := range []string{home, branch, "ALL"} {
		wantFields(t, result(place), before[i])
	}
	// Both sides carry the same command, and no account appears in cash.
	sides := []string{}
	for _, place := range []string{home, branch} {
		v := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, fiscalRead, at(place, fiscalBody{}), 200, "", ""))
		row := v["entries"].([]any)[0].(fiscalBody)
		if row["kind"] != "TRANSFER" || row["transfer_id"] != last {
			t.Fatal("side of the transfer", row)
		}
		sides = append(sides, row["operation_id"].(string))
		card := x.valid(t, "EnterpriseFiscalStockHistory", x.call(t, x.owner, "/fiscal/stock/history", at(place, fiscalBody{"sku": sku, "revision": x.stockAt(t, place, sku, map[string]int{home: 0, branch: 3000}[place], map[string]int{home: 0, branch: 1000}[place])}), 200, "", ""))
		if card["movements"].([]any)[0].(fiscalBody)["kind"] != "TRANSFER" {
			t.Fatal("stock card")
		}
		x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": row["operation_id"]}, 404, "NOT_FOUND", "")
		x.call(t, x.finance, "/fiscal/drafts/create", fiscalCommand(t, fiscalBody{"sale_id": row["operation_id"], "model": "55"}), 422, "VALIDATION_FAILED", "")
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "RETURN", "original_id": row["operation_id"]}), 422, "VALIDATION_FAILED", "")
	}
	// The destination side undoes both.
	undo := fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": sides[1]})
	x.call(t, x.owner, fiscalPost, undo, 200, "", "")
	x.stockAt(t, home, sku, 2000, 667)
	x.stockAt(t, branch, sku, 1000, 333)
	x.call(t, x.owner, fiscalPost, undo, 200, "", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": sides[0]}), 409, "CONFLICT", "")
	for i, place := range []string{home, branch, "ALL"} {
		wantFields(t, result(place), before[i])
	}
	// A later movement in either place closes the way back.
	again := x.fiscalEntry(t, move(home, branch, sku, 1000, 4))
	x.fiscalEntry(t, at(branch, fiscalBody{"kind": "SALE", "sku": sku, "unit": "L", "quantity_milli": 1, "amount_centavos": 10}))
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": again}), 409, "STOCK_CHANGED", "")

	// Another legal entity is another taxpayer.
	other := x.call(t, x.owner, "/legal-entities/create", fiscalBody{"schema_version": 1, "operation_id": onboardingID(t), "kind": "COMPANY",
		"legal_name": "Synthetic second company", "identifier": previewBuyer, "establishment": fiscalBody{"declared_role": "HEAD_OFFICE", "municipality_code": "5107925"}}, 201, "", "")["establishment_id"].(string)
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, move(home, other, sku, 1, 5)), 409, "ESTABLISHMENT_PAIR_REFUSED", "")

	// A withdrawn establishment closes to new business and can be emptied.
	x.call(t, x.owner, "/legal-entities/"+entity+"/withdraw", fiscalBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(branch, fiscalBody{"kind": "SERVICE", "amount_centavos": 1})), 409, "ESTABLISHMENT_CLOSED", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, move(home, branch, sku, 1, 5)), 409, "ESTABLISHMENT_CLOSED", "")
	x.call(t, x.owner, fiscalPost, fiscalCommand(t, at(branch, fiscalBody{"kind": "WITHDRAWAL", "sku": sku, "unit": "L", "quantity_milli": 1999})), 200, "", "")
	x.stockAt(t, branch, sku, 0, 0)
	for _, row := range x.places(t, x.owner)["establishments"].([]any) {
		if e := row.(fiscalBody); (e["establishment_id"] == other) != e["active"].(bool) {
			t.Fatal("state of a declaration", e)
		}
	}
}

// B-BR-FIS-145 in two places. A count holds the earlier facts of its own
// establishment only, and a transfer comes after the counts of both sides.
func TestFiscalEstablishmentAfterCount(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	month, day := x.fiscalMonth(t)
	start, err := time.Parse("2006-01", month)
	if err != nil {
		t.Fatal(err)
	}
	on := func(n int, fields fiscalBody) fiscalBody {
		fields = maps.Clone(fields)
		fields["occurred_on"] = start.AddDate(0, -1, n-1).Format("2006-01-02")
		return fields
	}
	refuse := func(fields fiscalBody, status int, code, field string) {
		t.Helper()
		x.call(t, x.owner, fiscalPost, fiscalCommand(t, fields), status, code, field)
	}
	early := func(fields fiscalBody) { t.Helper(); refuse(fields, 422, "VALIDATION_FAILED", "occurred_on:TOO_EARLY") }
	changed := func(fields fiscalBody) { t.Helper(); refuse(fields, 409, "STOCK_CHANGED", "") }
	fact := func(kind, place, sku string, quantity, amount int) fiscalBody {
		f := at(place, fiscalBody{"kind": kind, "sku": sku, "unit": "UN", "quantity_milli": quantity})
		if amount > 0 {
			f["amount_centavos"] = amount
		}
		return f
	}
	count := func(place, sku string, quantity, revision int) fiscalBody {
		f := fact("COUNT", place, sku, quantity, 0)
		f["expected_revision"] = revision
		return f
	}
	undo := func(id string) fiscalBody { return fiscalBody{"kind": "REVERSAL", "original_id": id} }

	for _, c := range []struct{ sku, counted, other string }{{"ORIGIN", home, branch}, {"DESTINATION", branch, home}} {
		bought := map[string]string{}
		for _, place := range []string{home, branch} {
			bought[place] = x.fiscalEntry(t, on(1, fact("PURCHASE", place, c.sku, 10000, 1000)))
		}
		counted := x.fiscalEntry(t, on(20, count(c.counted, c.sku, 10000, 1)))
		early(on(10, fact("SALE", c.counted, c.sku, 1000, 300)))
		early(on(19, move(home, branch, c.sku, 1000, x.stockAt(t, home, c.sku, 10000, 1000))))
		// The other shelf was not counted, so it takes its own late facts.
		x.fiscalEntry(t, on(10, fact("SALE", c.other, c.sku, 1000, 300)))
		x.fiscalEntry(t, on(11, fiscalBody{"kind": "CORRECTION", "corrects_id": bought[c.other], "quantity_delta_milli": 1000, "value_delta_centavos": 100, "expected_revision": 2}))
		x.fiscalEntry(t, on(12, count(c.other, c.sku, 10000, 3)))
		x.stockAt(t, c.counted, c.sku, 10000, 1000)

		// From the day of the later count on, the order of the records decides.
		early(on(19, move(home, branch, c.sku, 1000, x.stockAt(t, home, c.sku, 10000, 1000))))
		sent := x.fiscalEntry(t, on(20, move(home, branch, c.sku, 1000, x.stockAt(t, home, c.sku, 10000, 1000))))
		held := map[string]int{home: 9000, branch: 11000}[c.counted]
		again := x.fiscalEntry(t, count(c.counted, c.sku, held, x.stockAt(t, c.counted, c.sku, held, held/10)))
		// It found no difference, so only its position protects both sides.
		changed(undo(sent))
		x.stockAt(t, home, c.sku, 9000, 900)
		x.stockAt(t, branch, c.sku, 11000, 1100)
		x.fiscalEntry(t, undo(again))
		x.fiscalEntry(t, undo(sent))
		x.stockAt(t, home, c.sku, 10000, 1000)
		x.stockAt(t, branch, c.sku, 10000, 1000)

		// An undone count holds nothing. The count of the other place stays.
		x.fiscalEntry(t, undo(counted))
		early(on(11, move(home, branch, c.sku, 1000, x.stockAt(t, home, c.sku, 10000, 1000))))
		x.fiscalEntry(t, on(12, move(home, branch, c.sku, 1000, x.stockAt(t, home, c.sku, 10000, 1000))))
	}

	// One person counts a place while another records a transfer from before.
	today, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatal(err)
	}
	for i, place := range []string{home, branch, home, branch} {
		sku := fmt.Sprintf("TOGETHER-%d", i)
		for _, p := range []string{home, branch} {
			x.fiscalEntry(t, on(1, fact("PURCHASE", p, sku, 5000, 500)))
		}
		sent := move(home, branch, sku, 1000, 1)
		sent["occurred_on"] = today.AddDate(0, 0, -1).Format("2006-01-02")
		codes := x.fiscalRace(t, []fiscalBody{fiscalCommand(t, count(place, sku, 5000, 1)), fiscalCommand(t, sent)})
		if codes[200] != 1 || codes[409]+codes[422] != 1 {
			t.Fatal("a count and an earlier transfer were both applied", codes)
		}
	}
}

// B-BR-FIS-203 and 205 under concurrency. The pools never lend to each other
// and a race neither creates nor loses stock.
func TestFiscalEstablishmentRaces(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	const sku = "RACE"
	for _, place := range []string{home, branch} {
		x.fiscalEntry(t, at(place, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 900}))
	}
	// Eight sales of 1000 in each place against 3000: three win in each.
	var bodies []fiscalBody
	for i := range 16 {
		bodies = append(bodies, fiscalCommand(t, at([]string{home, branch}[i%2], fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 700})))
	}
	if codes := x.fiscalRace(t, bodies); codes[200] != 6 || codes[409] != 10 {
		t.Fatal("overdraft race", codes)
	}
	x.stockAt(t, home, sku, 0, 0)
	x.stockAt(t, branch, sku, 0, 0)

	// The same reviewed revision wins once, whatever the direction of others.
	revision := map[string]int{}
	for _, place := range []string{home, branch} {
		x.fiscalEntry(t, at(place, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 333}))
		revision[place] = x.stockAt(t, place, sku, 1000, 333)
	}
	bodies = nil
	for range 6 {
		bodies = append(bodies, fiscalCommand(t, move(home, branch, sku, 1000, revision[home])))
	}
	if codes := x.fiscalRace(t, bodies); codes[200] != 1 || codes[409] != 5 {
		t.Fatal("transfer race", codes)
	}
	x.stockAt(t, home, sku, 0, 0)
	now := x.stockAt(t, branch, sku, 2000, 666)

	// Sales of the origin against the transfer that empties it. Whoever wins,
	// 2000 units and 666 centavos are either sold or still in one pool.
	bodies = []fiscalBody{fiscalCommand(t, move(branch, home, sku, 2000, now)), fiscalCommand(t, move(branch, home, sku, 1500, now))}
	for range 4 {
		bodies = append(bodies, fiscalCommand(t, at(branch, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 700})))
	}
	if codes := x.fiscalRace(t, bodies); codes[200]+codes[409] != len(bodies) || codes[200] < 1 {
		t.Fatal("transfer against sale", codes)
	}
	// One order sent by ten calls is one transfer, and its two undo commands
	// give one result.
	x.fiscalEntry(t, at(home, fiscalBody{"kind": "PURCHASE", "sku": "ONCE", "unit": "UN", "quantity_milli": 3000, "amount_centavos": 1000}))
	order := fiscalCommand(t, move(home, branch, "ONCE", 1000, 1))
	order["operation_id"] = onboardingID(t)
	bodies = nil
	for range 5 {
		bodies = append(bodies, order, fiscalCommand(t, move(home, branch, "ONCE", 1, 1)))
	}
	if codes := x.fiscalRace(t, bodies); codes[200] < 1 || codes[200]+codes[409] != 10 {
		t.Fatal("repeated transfer", codes)
	}
	var orphans, drift int
	if err := x.f.Admin.QueryRow(t.Context(), `WITH e AS (SELECT * FROM org_fiscal_entries WHERE org_id=$1),
		heads AS (SELECT DISTINCT ON (establishment_id,sku) sku,quantity_after,value_after FROM e WHERE sku<>'' ORDER BY establishment_id,sku,sequence_no DESC),
		moves AS (SELECT sku,sum(quantity_after-quantity_before) AS quantity,sum(value_after-value_before) AS value FROM e WHERE sku<>'' AND transfer_id IS NULL GROUP BY sku),
		held AS (SELECT sku,sum(quantity_after) AS quantity,sum(value_after) AS value FROM heads GROUP BY sku)
		SELECT (SELECT count(*) FROM (SELECT 1 FROM e WHERE transfer_id IS NOT NULL GROUP BY transfer_id
		  HAVING count(*)<>2 OR sum(quantity_after-quantity_before)<>0 OR sum(value_after-value_before)<>0) x),
		 (SELECT count(*) FROM held JOIN moves USING (sku) WHERE held.quantity<>moves.quantity OR held.value<>moves.value)`, x.scope.OrgID().String()).Scan(&orphans, &drift); err != nil {
		t.Fatal(err)
	}
	if orphans != 0 || drift != 0 {
		t.Fatal("stock was created or lost", orphans, drift)
	}
}

// BUC-FIS-207. A unit role reaches the establishment its unit names.
func TestFiscalEstablishmentRole(t *testing.T) {
	x := expenseSplitFixture(t)
	_, home, branch := twoPlaces(t, x)
	month, _ := x.fiscalMonth(t)
	local := x.as(t, "FINANCE", "UNIT")
	// The unit names no establishment yet, so nothing opens.
	x.call(t, local, fiscalRead, fiscalBody{}, 403, "FORBIDDEN", "fiscal.ledger.manage")
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_units SET establishment_id=$2,revision=revision+1 WHERE org_id=$1 AND id=$3`,
		x.scope.OrgID().String(), branch, x.unit); err != nil {
		t.Fatal(err)
	}
	v := x.places(t, local)
	if rows := v["establishments"].([]any); len(rows) != 1 || rows[0].(fiscalBody)["establishment_id"] != branch || v["company"] != false || v["required"] != true {
		t.Fatal("reach of the unit", v)
	}
	ours := func(p matrixPerson, path string, fields fiscalBody) fiscalBody {
		t.Helper()
		return x.call(t, p, path, fields, 200, "", "")
	}
	const sku = "LOCAL"
	stock := fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 800}
	ours(local, fiscalPost, fiscalCommand(t, at(branch, stock)))
	far := x.fiscalEntry(t, at(home, stock))
	sale := fiscalCommand(t, at(branch, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 900}))
	ours(local, fiscalPost, sale)
	id := sale["operation_id"]
	settle := fiscalBody{"kind": "SETTLE", "entry_id": id, "revision": 1, "amount_centavos": 900, "method": "PIX", "reference": "SYNTHETIC-2071"}
	ours(local, fiscalCashRecord, fiscalCommand(t, settle))
	draft := fiscalCommand(t, fiscalBody{"sale_id": id, "model": "55"})
	ours(local, "/fiscal/drafts/create", draft)
	ours(local, fiscalCashHistory, fiscalBody{"entry_id": id})
	ours(local, fiscalRead, at(branch, fiscalBody{}))
	for _, path := range []string{fiscalReport, fiscalCashRead, "/fiscal/cash/movements"} {
		permission := "fin.payment.record"
		if path == fiscalReport {
			permission = "fiscal.ledger.manage"
		}
		ours(local, path, at(branch, fiscalBody{"month": month}))
		x.call(t, local, path, at(home, fiscalBody{"month": month}), 404, "NOT_FOUND", "")
		x.call(t, local, path, at("ALL", fiscalBody{"month": month}), 403, "FORBIDDEN", permission)
	}
	// Records of the other establishment do not exist for this person.
	settle["entry_id"] = far
	plan := fiscalBody{"entry_id": far, "revision": 1, "schedule_revision": 0, "installments": []fiscalBody{{"due_date": "2029-10-12", "amount_centavos": 800}}}
	for path, fields := range map[string]fiscalBody{
		fiscalPost: at(home, stock), fiscalStock: at(home, fiscalBody{"sku": sku}), fiscalRead: at(home, fiscalBody{}), fiscalCashHistory: {"entry_id": far},
		"/fiscal/cash/terms": {"entry_id": far}, fiscalCashRecord: settle, "/fiscal/cash/schedule": plan, "/fiscal/drafts/create": {"sale_id": far, "model": "55"},
	} {
		switch path {
		case fiscalPost, fiscalCashRecord, "/fiscal/cash/schedule", "/fiscal/drafts/create":
			fields = fiscalCommand(t, fields)
		}
		x.call(t, local, path, fields, 404, "NOT_FOUND", "")
	}
	x.call(t, local, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": far}), 404, "NOT_FOUND", "")
	x.call(t, local, fiscalPost, fiscalCommand(t, move(branch, home, sku, 1, 2)), 404, "NOT_FOUND", "")
	x.call(t, local, fiscalPost, fiscalCommand(t, move(home, branch, sku, 1, 1)), 404, "NOT_FOUND", "")
	moved := x.fiscalEntry(t, move(home, branch, sku, 1, 1))
	x.call(t, local, fiscalPost, fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": moved}), 404, "NOT_FOUND", "")
	// What belongs to the whole company stays with the whole company.
	x.call(t, local, archiveListPath, fiscalBody{"month": month}, 403, "FORBIDDEN", "fiscal.document.read")
	x.call(t, local, archiveOpenPath, fiscalBody{"document_id": onboardingID(t)}, 403, "FORBIDDEN", "fiscal.document.read")
	x.call(t, local, archiveHoldPath, holdBody(t, onboardingID(t), "PLACE", 0), 403, "FORBIDDEN", "fiscal.document.approve")
	x.call(t, local, "/fiscal/journal/read", fiscalBody{}, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, local, fiscalCodes, fiscalBody{"table": "NBS", "query": "motor"}, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, local, fiscalDefault, fiscalCommand(t, fiscalBody{"establishment_id": branch}), 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, local, productReadPath, fiscalBody{"sku": sku}, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, local, "/fiscal/clients/list", fiscalBody{}, 403, "FORBIDDEN", "subs.plan.manage")

	// B-BR-FIS-232. Even the author of this draft needs company access
	// to read or change the personal details on it.
	buyer := x.party(t, nil)
	for path, fields := range map[string]fiscalBody{
		partyListPath: {}, partyReadPath: {"party_id": buyer}, partyDraftPath: {"draft_id": draft["operation_id"]},
		partySavePath: partyCommand(t, buyer, 1, nil), partyErasePath: partyErasure(t, buyer, 1),
		partyChoosePath: partyChoice(t, draft["operation_id"].(string), 0, buyer, 1),
	} {
		x.call(t, local, path, fields, 403, "FORBIDDEN", "fiscal.ledger.manage")
	}

	// The reach follows the unit and ends with the role.
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_units SET establishment_id=NULL,revision=revision+1 WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), x.unit); err != nil {
		t.Fatal(err)
	}
	x.call(t, local, fiscalRead, at(branch, fiscalBody{}), 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, local, fiscalPost, sale, 403, "FORBIDDEN", "fiscal.ledger.manage")
}

// BUC-FIS-208. A signed client reaches its own list, never the company.
func TestFiscalEstablishmentClients(t *testing.T) { runFiscalBilling(t, "establishments") }

func (x splitFixture) testEstablishmentClients(t *testing.T) {
	t.Helper()
	month, _ := x.fiscalMonth(t)
	const grant, sku = "/fiscal/clients/grant", "API-2"
	old := x.integration(t, "ledger.read", "ledger.write", "cash.read")
	entity, home := previewCompany(t, x)
	used := 0
	ok := func(c fiscalIntegration, action string, fields fiscalBody) fiscalBody {
		t.Helper()
		used++
		return c.check(t, c.sign(t, action, fields, 0), 200, "", used)
	}
	no := func(c fiscalIntegration, action string, fields fiscalBody, status int, code string) {
		t.Helper()
		c.check(t, c.sign(t, action, fields, 0), status, code, 0)
	}
	buy := fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 2000, "amount_centavos": 800}
	ok(old, "entries/post", fiscalCommand(t, buy))
	branch := x.branch(t, entity, previewBranch)

	// The key made before the branch still means the first establishment.
	no(old, "entries/post", fiscalCommand(t, buy), 409, "ESTABLISHMENT_REQUIRED")
	ok(old, "stock/read", at(home, fiscalBody{"sku": sku}))
	no(old, "stock/read", at(branch, fiscalBody{"sku": sku}), 404, "NOT_FOUND")
	no(old, "entries/post", fiscalCommand(t, at(branch, buy)), 404, "NOT_FOUND")
	no(old, "report/read", at("ALL", fiscalBody{"month": month}), 403, "FORBIDDEN")

	body := func(places ...string) fiscalBody {
		c := fiscalCommand(t, fiscalBody{"days": 30, "scopes": []string{"ledger.read"}, "public_key": "ed25519:l437lfKiydvZ07K5a4ua-4Pz01AQEwgzdt3k8O3QhhA"})
		if len(places) > 0 {
			c["establishment_ids"] = places
		}
		return c
	}
	x.call(t, x.owner, grant, body(), 409, "ESTABLISHMENT_REQUIRED", "")
	x.call(t, x.owner, grant, body(onboardingID(t)), 404, "NOT_FOUND", "")
	x.call(t, x.owner, grant, body(branch, branch), 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, grant, body("ALL"), 422, "VALIDATION_FAILED", "")
	local := x.integrationAt(t, []string{branch}, "ledger.read", "ledger.write", "cash.read", "cash.write", "schedule.read", "schedule.write")
	for _, row := range x.clients(t, used, true) {
		c := row.(fiscalBody)
		if list, named := c["establishment_ids"].([]any); named != (c["client_id"] == local.id) || named && (len(list) != 1 || list[0] != branch) {
			t.Fatal("list of the grant", c)
		}
	}
	ok(local, "entries/post", fiscalCommand(t, at(branch, buy)))
	sale := fiscalCommand(t, at(branch, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 900}))
	ok(local, "entries/post", sale)
	ok(local, "cash/record", fiscalCommand(t, fiscalBody{"kind": "SETTLE", "entry_id": sale["operation_id"], "revision": 1, "amount_centavos": 900, "method": "PIX", "reference": "SYNTHETIC-2081"}))
	ok(local, "cash/read", at(branch, fiscalBody{"month": month}))
	far := x.fiscalEntry(t, at(home, fiscalBody{"kind": "SERVICE", "amount_centavos": 100}))
	ok(local, "drafts/create", fiscalCommand(t, fiscalBody{"sale_id": sale["operation_id"], "model": "55"}))
	no(local, "drafts/create", fiscalCommand(t, fiscalBody{"sale_id": far, "model": "NFSE"}), 404, "NOT_FOUND")
	no(local, "cash/read", at("ALL", fiscalBody{"month": month}), 403, "FORBIDDEN")
	no(local, "cash/movements", at(home, fiscalBody{"month": month}), 404, "NOT_FOUND")
	no(local, "cash/history", fiscalBody{"entry_id": far}, 404, "NOT_FOUND")
	no(local, "cash/terms", fiscalBody{"entry_id": far}, 404, "NOT_FOUND")
	no(local, "entries/post", fiscalCommand(t, fiscalBody{"kind": "REVERSAL", "original_id": far}), 404, "NOT_FOUND")
	no(local, "entries/post", fiscalCommand(t, move(branch, home, sku, 1, 2)), 404, "NOT_FOUND")
	// B-BR-FIS-193. The state of a command says no more than that it exists.
	status := func(id any) fiscalBody { // Uncharged, so the counter stays.
		t.Helper()
		return local.check(t, local.sign(t, "operations/read", fiscalBody{"operation_id": id}, 0), 200, "", used)
	}
	state := status(far)
	if state["state"] != "USED_ELSEWHERE" || state["action"] != nil {
		t.Fatal("status of another establishment", state)
	}
	if state = status(sale["operation_id"]); state["state"] != "RECORDED" {
		t.Fatal("status of the own establishment", state)
	}
	both := x.integrationAt(t, []string{home, branch}, "ledger.read", "ledger.write")
	order := fiscalCommand(t, move(branch, home, sku, 500, 2))
	ok(both, "entries/post", order)
	if both.check(t, both.sign(t, "entries/post", order, 0), 200, "", used)["replayed"] != true {
		t.Fatal("signed transfer replay")
	}
	no(both, "report/read", at("ALL", fiscalBody{"month": month}), 403, "FORBIDDEN")
	x.stockAt(t, branch, sku, 500, 200)
	x.stockAt(t, home, sku, 2500, 1000)

	// B-BR-FIS-193 and 208. Knowing an identifier on the local ledger
	// does not reveal the whole transfer or a panel-only command.
	askBoth := func(id any) fiscalBody {
		t.Helper()
		return both.check(t, both.sign(t, "operations/read", fiscalBody{"operation_id": id}, 0), 200, "", used)
	}
	undo := x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": order["operation_id"]})
	for _, id := range []any{order["operation_id"], undo} {
		if state := askBoth(id); state["state"] != "RECORDED" || state["same_client"] != (id == order["operation_id"]) {
			t.Errorf("unexpected transfer receipt for both establishments %v", state["state"])
		}
		if state := status(id); len(state) != 3 || state["state"] != "USED_ELSEWHERE" {
			t.Errorf("one side learned transfer status %v", state["state"])
		}
	}
	opening := x.fiscalEntry(t, at(branch, fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 550}))
	reversal := x.fiscalEntry(t, fiscalBody{"kind": "REVERSAL", "original_id": opening})
	for _, id := range []string{opening, reversal} {
		if state := askBoth(id); len(state) != 3 || state["state"] != "USED_ELSEWHERE" {
			t.Errorf("signed client learned opening cash status %v", state["state"])
		}
	}

	// The document, its draft and payment receipts all belong to the
	// same panel-only command, even with both ledger and cash scopes.
	x.fiscalEntry(t, at(branch, fiscalBody{"kind": "PURCHASE", "sku": "SHIRT", "unit": "UN", "quantity_milli": 3000, "amount_centavos": 300}))
	no(local, "entries/post", at(branch, orderCommand(t, "31")), 400, "MALFORMED")
	doc := x.fiscalEntry(t, at(branch, orderCommand(t, "31")))
	rows, err := x.f.Admin.Query(t.Context(), "SELECT operation_id::text FROM org_audit_events WHERE org_id=$1 AND target_id=$2", x.scope.OrgID().String(), doc)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if rows.Err() != nil || len(ids) != 5 {
		t.Fatal("commercial receipts", len(ids), rows.Err())
	}
	for _, id := range ids {
		if state := status(id); len(state) != 3 || state["state"] != "USED_ELSEWHERE" {
			t.Error("commercial receipt disclosed", state["state"])
		}
	}

	// B-BR-FIS-281..282. A cash grant does not recover panel write-offs
	// or post reviewed allocations, even at its own establishment.
	one := x.fiscalEntry(t, at(branch, fiscalBody{"kind": "SERVICE", "amount_centavos": 1000}))
	two := x.fiscalEntry(t, at(branch, fiscalBody{"kind": "SERVICE", "amount_centavos": 500}))
	parts := at(branch, allocation(t, one, two))
	no(local, "cash/record", parts, 400, "MALFORMED")
	off := at(branch, fiscalCommand(t, fiscalBody{"kind": "WRITE_OFF", "revision": 1, "entry_id": two, "amount_centavos": 500, "write_off_reason": "UNCOLLECTIBLE"}))
	no(local, "cash/record", off, 400, "MALFORMED")
	x.call(t, x.finance, fiscalCashRecord, off, 200, "", "")
	if state := status(off["operation_id"]); len(state) != 3 || state["state"] != "USED_ELSEWHERE" {
		t.Error("panel write-off disclosed")
	}
	parts["allocations"].([]fiscalBody)[1]["entry_id"] = far
	x.call(t, x.finance, fiscalCashRecord, parts, 404, "NOT_FOUND", "")
	wantFields(t, x.fiscalAccount(t, one), fiscalBody{"balance_centavos": 1000.0, "revision": 1.0})
}
