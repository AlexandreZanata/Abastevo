//go:build integration

package adapters_test

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/exports"
)

// B-BR-FIS-259. With the four files alone, an accountant explains each open
// balance: what the entries created less the principal that was cleared. The
// bank amount is not enough once a payment has interest, a discount or a fee,
// and a write-off clears a debt without any money.
func TestFiscalAccountantFilesExplainEachBalance(t *testing.T) {
	x := newExportFixture(t)
	month, _ := x.fiscalMonth(t)
	book := func(fields fiscalBody) string { return x.fiscalEntry(t, fields) }
	cash := func(fields fiscalBody) string {
		cmd := fiscalCommand(t, fields)
		x.call(t, x.finance, fiscalCashRecord, cmd, 200, "", "")
		return cmd["operation_id"].(string)
	}
	a, b := book(fiscalBody{"kind": "SERVICE", "amount_centavos": 1200}), book(fiscalBody{"kind": "SERVICE", "amount_centavos": 500})
	x.call(t, x.finance, fiscalCashRecord, allocation(t, a, b), 200, "", "")
	lost := book(fiscalBody{"kind": "SERVICE", "amount_centavos": 700})
	cash(fiscalBody{"kind": "WRITE_OFF", "entry_id": lost, "revision": 1, "amount_centavos": 700, "write_off_reason": "UNCOLLECTIBLE"})
	rent := book(fiscalBody{"kind": "EXPENSE", "amount_centavos": 300})
	forgiven := cash(fiscalBody{"kind": "WRITE_OFF", "entry_id": rent, "revision": 1, "amount_centavos": 300, "write_off_reason": "FORGIVEN"})
	restored := cash(fiscalBody{"kind": "REVERSE", "entry_id": rent, "revision": 2, "original_id": forgiven})
	undone := book(fiscalBody{"kind": "SERVICE", "amount_centavos": 900})
	cash(fiscalBody{"kind": "ALLOCATE", "reference": "SYNTHETIC-2591", "method": "PIX", "direction": "IN", "revision": 1, "amount_centavos": 902,
		"allocations": []fiscalBody{{"entry_id": undone, "revision": 1, "principal_centavos": 900, "interest_centavos": 5, "discount_centavos": 0, "fee_centavos": 3}}})
	history := x.call(t, x.finance, fiscalCashHistory, fiscalBody{"entry_id": undone}, 200, "", "")
	settled := history["events"].([]any)[0].(fiscalBody)["operation_id"]
	cash(fiscalBody{"kind": "REVERSE", "entry_id": undone, "revision": 2, "original_id": settled})
	goods := book(fiscalBody{"kind": "PURCHASE", "sku": "WOOD", "unit": "UN", "quantity_milli": 3000, "amount_centavos": 1000})
	x.call(t, x.owner, fiscalPost, quantityReturn(t, "SUPPLIER_RETURN", goods, 1000, 1), 200, "", "")
	order := orderForCash(t, x.splitFixture)
	document := order["operation_id"].(string)
	x.call(t, x.owner, fiscalPost, order, 200, "", "")
	var second string
	for _, raw := range x.call(t, x.owner, fiscalRead, fiscalBody{}, 200, "", "")["entries"].([]any) {
		if e := raw.(fiscalBody); e["document_id"] == document && e["line_number"] == 2.0 {
			second = e["operation_id"].(string)
		}
	}
	x.call(t, x.owner, fiscalPost, quantityReturn(t, "CUSTOMER_RETURN", second, 1000, 2), 200, "", "")

	period := fiscalBody{"from": month, "to": month}
	entries, _ := x.list4(t, x.finance, exports.EntryListKind, period)
	flows, _ := x.list4(t, x.finance, exports.CashListKind, period)
	open, _ := x.list4(t, x.finance, exports.OpenBalanceKind, fiscalBody{})

	// Follow the links of each entry to the account that owns it.
	account, balance := map[string]string{}, map[string]int64{}
	for _, r := range entries {
		id := r["entry_id"]
		account[id] = id
		if r["document_id"] != "" {
			account[id] = r["document_id"]
		} else if r["corrects_id"] != "" {
			account[id] = account[r["corrects_id"]]
		}
		due := accountantCents(t, r["revenue"]) - accountantCents(t, r["expense"])
		if r["kind"] == "PURCHASE" || r["kind"] == "SUPPLIER_RETURN" {
			due = accountantCents(t, r["adjustment"]) - accountantCents(t, r["stock_value_delta"])
		}
		balance[account[id]] += due
	}
	for _, r := range flows {
		principal := accountantCents(t, r["principal"])
		bank, fee := principal+accountantCents(t, r["interest"])-accountantCents(t, r["discount"]), accountantCents(t, r["fee"])
		if r["direction"] == "OUT" {
			principal = -principal
		}
		// A reversal returns the parts of the payment that it undoes.
		if (r["direction"] == "OUT") != (r["kind"] == "REVERSE") {
			fee = -fee
		}
		if r["write_off_reason"] != "" {
			bank = 0
		}
		if bank-fee != accountantCents(t, r["amount"]) {
			t.Error("the parts do not explain the bank amount", r)
		}
		balance[r["entry_id"]] -= principal
	}
	for _, r := range open {
		amount := accountantCents(t, r["open_amount"])
		if r["direction"] == "OUT" {
			amount = -amount
		}
		balance[r["entry_id"]] -= amount
	}
	for id, left := range balance {
		if left != 0 {
			t.Errorf("account %s is %d centavos away from its open balance", id[len(id)-4:], left)
		}
	}
	// 200 of the first service, the restored rent, the undone payment, two
	// thirds of the goods and the refund of the order. The written off service
	// is not open.
	if len(open) != 5 {
		t.Error("open accounts", len(open))
	}
	reasons := map[string]string{}
	for _, r := range flows {
		if r["kind"] == "WRITE_OFF" || r["movement_id"] == restored {
			reasons[r["entry_id"]+r["kind"]] = r["write_off_reason"]
		}
	}
	if len(reasons) != 3 || reasons[lost+"WRITE_OFF"] != "UNCOLLECTIBLE" || reasons[rent+"WRITE_OFF"] != "FORGIVEN" || reasons[rent+"REVERSE"] != "FORGIVEN" {
		t.Error("write-offs", reasons)
	}
}
