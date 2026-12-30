//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

// BUC-FIS-130, 133, 138, 141, 143, 145 and 148 through the signed API.
func TestFiscalEverydayClients(t *testing.T) { runFiscalBilling(t, "everyday") }

func (x splitFixture) testEverydayClients(t *testing.T) {
	t.Helper()
	c, used := x.integration(t, "ledger.read", "ledger.write", "cash.read", "cash.write"), 0
	send := func(action string, body fiscalBody) string {
		t.Helper()
		used++
		c.check(t, c.sign(t, action, body, 0), 200, "", used)
		return body["operation_id"].(string)
	}
	post := func(fields fiscalBody) string { t.Helper(); return send("entries/post", fiscalCommand(t, fields)) }
	refuse := func(action string, fields fiscalBody, status int, code string) {
		t.Helper()
		c.check(t, c.sign(t, action, fiscalCommand(t, fields), 0), status, code, 0)
	}
	const sku, posting, cash = "API-1", "entries/post", "cash/record"
	_, day := x.fiscalMonth(t)
	today, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatal(err)
	}
	past := today.AddDate(0, -2, 0).Format("2006-01-02")

	open := fiscalBody{"kind": "OPENING", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 100, "occurred_on": past}
	post(open)
	refuse(posting, open, 409, "OPENING_UNAVAILABLE")
	debt := post(fiscalBody{"kind": "OPENING_PAYABLE", "amount_centavos": 700, "occurred_on": past})
	opening := fiscalBody{"kind": "OPENING_CASH", "amount_centavos": 700}
	refuse(posting, opening, 404, "NOT_FOUND")
	opened := fiscalCommand(t, opening)
	x.call(t, x.owner, fiscalPost, opened, 200, "", "")
	refuse(posting, fiscalBody{"kind": "REVERSAL", "original_id": opened["operation_id"]}, 404, "NOT_FOUND")

	buy := post(fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 300})
	sale := post(fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 500, "amount_centavos": 900})
	fix := fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": 0, "value_delta_centavos": 100, "expected_revision": 2}
	refuse(posting, fix, 409, "STOCK_CHANGED")
	fix["expected_revision"] = 3
	fix["expected_acquired_quantity_milli"], fix["expected_acquired_value_centavos"] = 1000, 299
	refuse(posting, fix, 409, "STOCK_CHANGED")
	fix["expected_acquired_value_centavos"] = 300
	post(fix)
	refuse(posting, fiscalBody{"kind": "COUNT", "sku": sku, "unit": "UN", "quantity_milli": 1, "expected_revision": 4, "occurred_on": past}, 422, "VALIDATION_FAILED")
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 400.0})
	refuse(posting, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 9000, "amount_centavos": 1}, 409, "STOCK_INSUFFICIENT")
	refuse(posting, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "KG", "quantity_milli": 1, "amount_centavos": 1}, 422, "STOCK_PRODUCT_MISMATCH")
	// B-BR-FIS-145. Neither the opening nor the count takes an earlier fact again.
	before, between := today.AddDate(0, -3, 0).Format("2006-01-02"), today.AddDate(0, -1, 0).Format("2006-01-02")
	late := fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 1, "amount_centavos": 1, "occurred_on": before}
	refuse(posting, late, 422, "VALIDATION_FAILED")
	post(fiscalBody{"kind": "COUNT", "sku": sku, "unit": "UN", "quantity_milli": 1500, "expected_revision": 4})
	late["occurred_on"] = between
	refuse(posting, late, 422, "VALIDATION_FAILED")
	refuse(posting, fiscalBody{"kind": "CORRECTION", "corrects_id": buy, "quantity_delta_milli": -1, "value_delta_centavos": 0, "expected_revision": 5}, 409, "STOCK_CHANGED")
	wantFields(t, x.fiscalStock(t, sku), fiscalBody{"quantity_milli": 1500.0, "revision": 5.0})
	refuse(posting, fiscalBody{"kind": "EXPENSE", "amount_centavos": 1, "occurred_on": today.AddDate(0, 0, 2).Format("2006-01-02")}, 422, "VALIDATION_FAILED")

	draft := send("drafts/create", fiscalCommand(t, fiscalBody{"sale_id": sale, "model": "55"}))
	send("drafts/create", fiscalCommand(t, fiscalBody{"sale_id": sale, "model": "65", "replaces_id": draft}))

	part := func(entry string, revision, amount int) fiscalBody {
		return fiscalBody{"kind": "SETTLE", "entry_id": entry, "revision": revision, "amount_centavos": amount, "method": "TRANSFER",
			"reference": "SYNTHETIC-1481", "transaction_centavos": 1000, "occurred_on": day}
	}
	send(cash, fiscalCommand(t, part(debt, 1, 700)))
	refuse(cash, part(buy, 2, 301), 409, "BANK_REFERENCE_IN_USE")
	refuse(cash, part(buy, 1, 300), 409, "CONFLICT")
	send(cash, fiscalCommand(t, part(buy, 2, 300)))
	feed := c.check(t, c.sign(t, "cash/movements", fiscalBody{"month": day[:7]}, 0), 200, "", used+1)
	used++
	wantFields(t, feed["items"].([]any)[0].(fiscalBody)["event"].(fiscalBody), fiscalBody{"occurred_on": day})
	// The customer sends back half the sale. A different operation
	// cannot use that revision, even for a supplier return.
	post(fiscalBody{"kind": "CUSTOMER_RETURN", "corrects_id": sale, "quantity_milli": 250, "expected_revision": 5})
	wantFields(t, x.fiscalAccount(t, sale), fiscalBody{"due_centavos": 450.0, "returned": true})
	back := fiscalBody{"kind": "SUPPLIER_RETURN", "corrects_id": buy, "quantity_milli": 500, "expected_revision": 5}
	refuse(posting, back, 409, "STOCK_CHANGED")
	back["expected_revision"] = 6
	post(back)
	wantFields(t, x.fiscalAccount(t, buy), fiscalBody{"due_centavos": 200.0, "state": "OVERPAID"})
	x.clients(t, used, true)
}
