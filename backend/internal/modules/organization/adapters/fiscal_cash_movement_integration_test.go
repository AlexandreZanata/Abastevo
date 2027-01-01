//go:build integration

package adapters_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// B-BR-FIS-043. Movement amounts belong to the cash posting month, while
// the obligation and its balance remain in the source account's month.
const fiscalCashMovementsPath = "/fiscal/cash/movements"

func cashMovementPage(t *testing.T, x splitFixture, actor matrixPerson, q statementBody) statementBody {
	t.Helper()
	page := x.call(t, actor, fiscalCashMovementsPath, q, 200, "", "")
	checkStatementPrivacy(t, page)
	if len(page) != 8 || page["month"] != q["month"] {
		t.Fatal("unexpected cash movement envelope")
	}
	x.valid(t, "EnterpriseFiscalCashMovements", page)
	items := page["items"].([]any)
	if len(items) > 50 || page["more"] != (page["next_cursor"] != "") || page["more"] == true && len(items) != 50 {
		t.Fatal("invalid movement page boundary")
	}
	for _, raw := range items {
		item := raw.(statementBody)
		event := item["event"].(statementBody)
		if len(item) != 6 || len(event) != 9 || event["kind"] == "MATCH" {
			t.Fatal("unexpected movement fields or a non-monetary event")
		}
	}
	return page
}

func cashMovementTotals(t *testing.T, page statementBody, in, out, net string, pending int) {
	t.Helper()
	if page["inflow_centavos"] != in || page["outflow_centavos"] != out ||
		page["net_centavos"] != net || page["unmatched"] != float64(pending) {
		t.Fatalf("unexpected movement totals for %s", page["month"])
	}
}

// Only the disposable administrator moves synthetic facts onto fixed local
// dates. All source postings, settlements and follow-ups use the company API.
func cashMovementDates(t *testing.T, x splitFixture, entries, events map[string]string) {
	t.Helper()
	for table, dates := range map[string]map[string]string{"org_fiscal_entries": entries, "org_fiscal_cash": events} {
		for id, at := range dates {
			tag, err := x.f.Admin.Exec(t.Context(), `UPDATE `+table+` SET
				recorded_at=$3::text::timestamp AT TIME ZONE 'America/Cuiaba',
				reporting_day=$3::text::timestamp::date,reporting_zone='America/Cuiaba'
				WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), id, at)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatal("set synthetic company reporting day")
			}
		}
	}
}

func TestFiscalCashMovementReportingMonth(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = statementBody
	purchase := onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": purchase, "kind": "PURCHASE",
		"sku": "TABLE-01", "unit": "UN", "quantity_milli": 1000, "amount_centavos": 250}, 200, "", "")
	service := statementEntry(t, x, "SERVICE", 1200)
	expense := statementEntry(t, x, "EXPENSE", 100)
	book := func(entry string, revision int, kind string, fields obj) string {
		t.Helper()
		id := onboardingID(t)
		fields["schema_version"], fields["operation_id"], fields["entry_id"] = 1, id, entry
		fields["revision"], fields["kind"] = revision, kind
		x.call(t, x.finance, fiscalCashRecord, fields, 200, "", "")
		return id
	}
	supplier := book(purchase, 1, "SETTLE", obj{"amount_centavos": 250, "method": "TRANSFER", "reference": "SYNTHETIC-STOCK"})
	paid := book(service, 1, "SETTLE", obj{"amount_centavos": 1200, "method": "PIX", "reference": "SYNTHETIC-SALE"})
	correction := onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"schema_version": 1, "operation_id": correction, "kind": "RETURN", "original_id": service}, 200, "", "")
	refund := book(service, 3, "REFUND", obj{"amount_centavos": 350, "method": "PIX", "reference": "SYNTHETIC-REFUND"})
	card := book(service, 4, "REFUND", obj{"amount_centavos": 850, "method": "CARD", "reference": "SYNTHETIC-CARD"})
	match := book(service, 5, "MATCH", obj{"original_id": paid, "amount_centavos": 1200, "direction": "IN", "reference": "SYNTHETIC-SALE"})
	reverse := book(service, 6, "REVERSE", obj{"original_id": refund})
	cash := book(expense, 1, "SETTLE", obj{"amount_centavos": 100, "method": "CASH", "reference": "SYNTHETIC-CASH"})
	checked := book(expense, 2, "MATCH", obj{"original_id": cash, "amount_centavos": 100, "direction": "OUT", "reference": "SYNTHETIC-CASH"})
	void := book(expense, 3, "REVERSE", obj{"original_id": cash})
	// Local month end is already the next UTC month for both the purchase
	// and the card refund. A later match or reversal can change their flags.
	entries := map[string]string{purchase: "2025-01-31 23:58", service: "2025-01-31 23:59",
		expense: "2025-02-01 08:30", correction: "2025-02-03 08:30"}
	events := map[string]string{supplier: "2025-02-01 00:01", paid: "2025-02-02 08:00",
		refund: "2025-02-04 09:00", cash: "2025-02-04 10:00", checked: "2025-02-04 11:00", void: "2025-02-04 12:00",
		card: "2025-02-28 23:59", match: "2025-03-01 00:01", reverse: "2025-03-01 00:02"}
	cashMovementDates(t, x, entries, events)
	before := statementSnapshot(t, x)
	expected := map[string]obj{}
	for _, entry := range []string{purchase, service, expense} {
		h := statementHistory(t, x, obj{"entry_id": entry})
		source := h["item"].(obj)
		for _, raw := range h["events"].([]any) {
			event := raw.(obj)
			id := event["operation_id"].(string)
			expected[id] = obj{"entry_id": entry, "entry_kind": source["kind"], "sku": source["sku"],
				"origin_day": entries[entry][:10], "reporting_day": events[id][:10], "event": event}
		}
	}
	check := func(q obj, in, out, net string, pending int, ids ...string) {
		t.Helper()
		page := cashMovementPage(t, x, x.finance, q)
		cashMovementTotals(t, page, in, out, net, pending)
		items := page["items"].([]any)
		if len(items) != len(ids) || page["more"] != false {
			t.Fatal("incorrect filtered movement count")
		}
		for i, id := range ids {
			if !reflect.DeepEqual(items[i], expected[id]) {
				t.Fatalf("movement %d disagrees with the account history or local date", i)
			}
		}
		if len(q) == 1 {
			overview := x.call(t, x.owner, fiscalCashRead, q, 200, "", "")
			originPending := 0
			if q["month"] == "2025-01" {
				originPending = 2
			}
			cashMovementTotals(t, overview, in, out, net, originPending)
		}
	}
	feb := obj{"month": "2025-02"}
	check(obj{"month": "2025-01"}, "0", "0", "0", 0)
	check(feb, "1300", "1550", "-250", 2, card, void, cash, refund, paid, supplier)
	check(obj{"month": "2025-03"}, "350", "0", "350", 0, reverse)
	check(statementWith(feb, "status", "PENDING"), "0", "1100", "-1100", 2, card, supplier)
	check(statementWith(feb, "direction", "IN"), "1300", "0", "1300", 0, void, paid)
	check(statementWith(feb, "method", "CASH"), "100", "100", "0", 0, void, cash)
	check(statementWith(feb, "method", "PIX"), "1200", "350", "850", 0, refund, paid)
	check(statementWith(feb, "method", "OTHER"), "0", "0", "0", 0)
	check(obj{"month": "2025-02", "status": "PENDING", "direction": "OUT", "method": "TRANSFER"}, "0", "250", "-250", 1, supplier)
	check(obj{"month": "2025-02", "status": "PENDING", "direction": "OUT", "method": "PIX"}, "0", "0", "0", 0)
	check(obj{"month": "2025-03", "direction": "IN", "method": "PIX"}, "350", "0", "350", 0, reverse)
	if statementSnapshot(t, x) != before {
		t.Fatal("a movement read mutated private state")
	}
}

func TestFiscalCashMovementFrozenPages(t *testing.T) {
	x := expenseSplitFixture(t)
	other := secondCheckoutCompany(t, x)
	type obj = statementBody
	const month = "2025-02"
	// An identical reference and month in another organization cannot
	// influence the page, its totals or its authenticated continuation.
	foreign := statementEntry(t, other, "SERVICE", 901)
	receipt := statementFlow(t, other, foreign, "SETTLE", "IN", "SYNTHETIC-SHARED", 901, 1)
	cashMovementDates(t, other, map[string]string{foreign: "2025-02-01"}, map[string]string{receipt["original_id"].(string): "2025-02-08"})
	query := obj{"month": month}
	cashMovementTotals(t, cashMovementPage(t, other, other.owner, query), "901", "0", "901", 1)

	service := statementEntry(t, x, "SERVICE", 100)
	lines, times := map[string]obj{}, map[string]string{}
	var ids []string
	for revision := 1; revision <= 52; revision++ {
		ref := strings.ToUpper(onboardingID(t))
		if revision == 1 {
			ref = "SYNTHETIC-SHARED"
		}
		line := statementFlow(t, x, service, "SETTLE", "IN", ref, 1, revision)
		id := line["original_id"].(string)
		// Force a tie spanning the page boundary in both earlier sort keys.
		lines[id], times[id] = line, "2025-02-08 09:00"
		ids = append(ids, id)
	}
	slices.Sort(ids)
	cashMovementDates(t, x, map[string]string{service: "2025-01-31 23:59"}, times)
	read := func(q obj) obj {
		t.Helper()
		return cashMovementPage(t, x, x.owner, q)
	}
	filtered := obj{"month": month, "status": "PENDING", "direction": "IN", "method": "PIX"}
	first, all := read(filtered), read(query)
	cashMovementTotals(t, first, "52", "0", "52", 52)
	if first["more"] != true || all["more"] != true || !reflect.DeepEqual(first["items"], all["items"]) {
		t.Fatal("missing movement continuation or inconsistent filters")
	}
	for i, raw := range first["items"].([]any) {
		if raw.(obj)["event"].(obj)["operation_id"] != ids[51-i] {
			t.Fatal("movement UUID tie-break is unstable")
		}
	}
	cursor := first["next_cursor"].(string)
	more := statementWith(filtered, "cursor", cursor)
	allMore := statementWith(query, "cursor", all["next_cursor"])
	history := statementHistory(t, x, obj{"entry_id": service})
	if history["more"] != true {
		t.Fatal("missing account history continuation")
	}
	bad := func(q obj) {
		t.Helper()
		x.call(t, x.owner, fiscalCashMovementsPath, q, 400, "MALFORMED", "")
	}
	for key, value := range (obj{"month": "2025-03", "method": "CASH", "direction": "OUT", "status": "PENDING"}) {
		changed := maps.Clone(more)
		if key == "status" {
			delete(changed, key)
		} else {
			changed[key] = value
		}
		bad(changed)
	}
	forged := []byte(cursor)
	i := len(forged) / 2
	if forged[i] == 'A' {
		forged[i] = 'B'
	} else {
		forged[i] = 'A'
	}
	bad(statementWith(more, "cursor", string(forged)))
	bad(statementWith(more, "cursor", all["next_cursor"]))
	bad(statementWith(more, "cursor", history["next_cursor"]))
	x.call(t, x.owner, fiscalCashRead, obj{"month": month, "cursor": cursor}, 400, "MALFORMED", "")
	x.call(t, x.finance, fiscalCashMovementsPath, more, 400, "MALFORMED", "")
	other.call(t, other.owner, fiscalCashMovementsPath, more, 400, "MALFORMED", "")

	// Post a new movement in the original month, then match and reverse
	// the last two rows in a later month. Race the reversal with page two.
	later := onboardingID(t)
	x.call(t, x.finance, fiscalCashRecord, obj{"schema_version": 1, "operation_id": later, "entry_id": service,
		"revision": 53, "kind": "SETTLE", "method": "OTHER", "reference": "SYNTHETIC-LATER", "amount_centavos": 3}, 200, "", "")
	cashMovementDates(t, x, nil, map[string]string{later: "2025-02-28 09:00"})
	statementReceipt(t, x, x.finance, statementBatch(t, statementWith(lines[ids[0]], "revision", 54)), false)
	reverse := obj{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": service,
		"revision": 55, "kind": "REVERSE", "original_id": ids[1]}
	written := make(chan int, 1)
	go func() {
		defer close(written)
		written <- matrixCallStatus(t, x.deviceFixtureState, x.router, x.finance, x.base+fiscalCashRecord, reverse)
	}()
	defer func() { <-written }()
	last := read(more)
	if <-written != 200 {
		t.Fatal("concurrent reversal failed")
	}
	cashMovementTotals(t, last, "52", "0", "52", 52)
	tail := last["items"].([]any)
	if last["more"] != false || len(tail) != 2 || !reflect.DeepEqual(last, read(more)) || !reflect.DeepEqual(last, read(allMore)) {
		t.Fatal("an earlier traversal drifted after a later settlement or follow-up")
	}
	for i, raw := range tail {
		event := raw.(obj)["event"].(obj)
		if event["operation_id"] != ids[1-i] || event["matched"] != false || event["reversed"] != false {
			t.Fatal("frozen follow-up flags changed or an original disappeared")
		}
	}
	pending := read(filtered)
	cashMovementTotals(t, pending, "50", "0", "50", 50)
	if pending["more"] != false || !reflect.DeepEqual(first["items"], pending["items"]) {
		t.Fatal("expected exactly fifty active PIX receipts and no next page")
	}
	fresh := read(query)
	cashMovementTotals(t, fresh, "55", "0", "55", 51)
	if fresh["more"] != true || fresh["items"].([]any)[0].(obj)["event"].(obj)["operation_id"] != later {
		t.Fatal("fresh movement not visible")
	}
	end := read(statementWith(query, "cursor", fresh["next_cursor"]))
	cashMovementTotals(t, end, "55", "0", "55", 51)
	rows := end["items"].([]any)
	if len(rows) != 3 || end["more"] != false {
		t.Fatal("incorrect fresh movement tail")
	}
	for i, raw := range rows {
		event := raw.(obj)["event"].(obj)
		if event["operation_id"] != ids[2-i] || event["matched"] != (i == 2) || event["reversed"] != (i == 1) {
			t.Fatal("fresh movement flags do not reflect the latest original state")
		}
	}
}

func TestFiscalCashMovementFilters(t *testing.T) {
	x := expenseSplitFixture(t)
	type obj = statementBody
	base := obj{"month": "2025-02"}
	x.call(t, x.as(t, "ADMIN", "ORG"), fiscalCashMovementsPath, base, 403, "FORBIDDEN", "fin.payment.record")
	for _, field := range []string{"month", "status", "method", "direction"} {
		for _, invalid := range []any{"", nil, 1} {
			x.call(t, x.owner, fiscalCashMovementsPath, statementWith(base, field, invalid), 400, "MALFORMED", "")
		}
	}
	for _, invalid := range []obj{{}, {"month": "2025-02", "cursor": nil}, {"month": "2025-02", "reference": "SYNTHETIC-PRIVATE"}} {
		x.call(t, x.owner, fiscalCashMovementsPath, invalid, 400, "MALFORMED", "")
	}
	for key, value := range (obj{"month": "2100-01", "status": "MATCHED", "method": "pix", "direction": "BOTH"}) {
		x.call(t, x.owner, fiscalCashMovementsPath, statementWith(base, key, value), 422, "VALIDATION_FAILED", "")
	}
	for _, month := range []string{"2000-01", "2099-12"} {
		page := cashMovementPage(t, x, x.finance, obj{"month": month, "cursor": ""})
		cashMovementTotals(t, page, "0", "0", "0", 0)
		if len(page["items"].([]any)) != 0 || page["more"] != false {
			t.Fatal("empty month returned movements")
		}
	}
}

func TestFiscalCashMovementDirectFinanceOnly(t *testing.T) {
	x := delegationHTTP(t)
	admin := x.person(t, "ADMIN", "ORG")
	grant := x.give(t, x.owner, admin, statementBody{"role": "FINANCE"})
	request := statementBody{"month": "2025-02", "status": "PENDING"}
	denied := func() {
		t.Helper()
		if x.state(t, x.owner, grant) != "ACTIVE" {
			t.Fatal("finance delegation missing")
		}
		x.ask(t, admin, fiscalCashMovementsPath, request, 403, "FORBIDDEN", "fin.payment.record")
	}
	denied()
	matrixAssign(t, x.deviceFixtureState, admin, "FINANCE", "ORG", "ACTIVE")
	x.ask(t, admin, fiscalCashMovementsPath, request, 200, "", "")
	matrixAssign(t, x.deviceFixtureState, admin, "ADMIN", "ORG", "ACTIVE")
	denied()
}
