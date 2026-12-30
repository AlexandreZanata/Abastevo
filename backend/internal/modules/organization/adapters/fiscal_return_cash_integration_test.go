//go:build integration

package adapters_test

import "testing"

// B-BR-FIS-277. An obligation that changes sign moves to the opposite side
// of the forecast, the accountant's books and the closure check together.
func TestFiscalReturnCash(t *testing.T) {
	for _, kind := range []string{"CUSTOMER_RETURN", "SUPPLIER_RETURN"} {
		t.Run(kind, func(t *testing.T) {
			x := expenseSplitFixture(t)
			month, _ := x.fiscalMonth(t)
			const sku = "BACK"
			var id string
			direction, refund, rev, face := "IN", "OUT", 1, 100.0
			if kind == "CUSTOMER_RETURN" {
				x.fiscalEntry(t, fiscalBody{"kind": "OPENING", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 41})
				id = x.fiscalEntry(t, fiscalBody{"kind": "SALE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 100})
			} else {
				id = x.fiscalEntry(t, fiscalBody{"kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 130})
				x.fiscalEntry(t, fiscalBody{"kind": "CORRECTION", "corrects_id": id, "expected_revision": 1, "quantity_delta_milli": 0, "value_delta_centavos": -30})
				direction, refund, rev, face = "OUT", "IN", 2, 130.0
			}
			write := func(path string, fields fiscalBody) {
				t.Helper()
				x.call(t, x.finance, path, fiscalCommand(t, fields), 200, "", "")
			}
			plan := func(number, amount int) {
				t.Helper()
				write(fiscalSchedule, fiscalBody{"entry_id": id, "revision": rev, "schedule_revision": number,
					"installments": []fiscalBody{{"due_date": "2099-12-31", "amount_centavos": amount}}})
			}
			flow := func(action string, amount int) fiscalBody {
				return fiscalBody{"kind": action, "entry_id": id, "revision": rev, "amount_centavos": amount, "method": "PIX", "reference": "SYNTHETIC-277-" + action}
			}
			check := func(period, side, amount string) {
				t.Helper()
				in, out, open := "0", "0", 0.0
				if side == "IN" {
					in = amount
				} else if side == "OUT" {
					out, open = amount, 1
				}
				totals := fiscalBody{"receivable_centavos": in, "payable_centavos": out}
				wantFields(t, x.call(t, x.finance, fiscalCashRead, fiscalBody{"month": month}, 200, "", ""), totals)
				for _, date := range []string{"UNDATED", "2099-12"} {
					agenda := x.call(t, x.finance, fiscalAgenda, fiscalBody{"period": date}, 200, "", "")
					if date == period {
						wantFields(t, agenda, totals)
					} else {
						wantFields(t, agenda, fiscalBody{"receivable_centavos": "0", "payable_centavos": "0"})
					}
				}
				aged := x.call(t, x.finance, accountantAgeing, fiscalBody{}, 200, "", "")
				wantFields(t, aged["receivable"].(fiscalBody), fiscalBody{"total_centavos": in})
				wantFields(t, aged["payable"].(fiscalBody), fiscalBody{"total_centavos": out})
				items := x.call(t, x.owner, "/lifecycle/open-items", fiscalBody{}, 200, "", "")["open_items"].(fiscalBody)
				wantFields(t, items, fiscalBody{"open_payables": open})
			}

			plan(0, 100)
			write(fiscalCashRecord, flow("SETTLE", 40))
			rev++
			stale := fiscalCommand(t, flow("REFUND", 7))
			first := quantityReturn(t, kind, id, 1000, 2)
			x.call(t, x.owner, fiscalPost, first, 200, "", "")
			rev++
			wantFields(t, x.fiscalAccount(t, id), fiscalBody{"face_centavos": face, "due_centavos": 67.0, "paid_centavos": 40.0, "balance_centavos": 27.0, "state": "PARTIAL", "direction": direction, "revision": float64(rev)})
			terms := x.call(t, x.finance, fiscalTerms, fiscalBody{"entry_id": id}, 200, "", "")
			value, present := terms["item"].(fiscalBody)["returned"]
			if present != (kind == "CUSTOMER_RETURN") || present && value != true {
				t.Fatal("missing or unexpected customer return marker")
			}
			if terms["schedule_revision"] != 1.0 || len(terms["installments"].([]any)) != 0 {
				t.Fatal("old terms survived a change in the amount due")
			}
			check("UNDATED", direction, "27")
			plan(1, 67)
			check("2099-12", direction, "27")
			x.call(t, x.owner, fiscalPost, quantityReturn(t, kind, id, 1000, 3), 200, "", "")
			rev++
			x.call(t, x.finance, fiscalCashRecord, stale, 409, "CONFLICT", "")
			x.call(t, x.finance, fiscalCashRecord, fiscalCommand(t, flow("REFUND", 8)), 409, "CONFLICT", "")
			wantFields(t, x.fiscalAccount(t, id), fiscalBody{"due_centavos": 33.0, "paid_centavos": 40.0, "balance_centavos": 7.0, "state": "OVERPAID", "direction": refund, "revision": float64(rev)})
			check("UNDATED", refund, "7")
			write(fiscalCashRecord, flow("REFUND", 7))
			rev++
			check("", "", "0")
			x.call(t, x.owner, fiscalPost, quantityReturn(t, kind, id, 1000, 4), 200, "", "")
			rev++
			wantFields(t, x.call(t, x.owner, fiscalPost, first, 200, "", ""), fiscalBody{"replayed": true})
			wantFields(t, x.fiscalAccount(t, id), fiscalBody{"due_centavos": 0.0, "paid_centavos": 33.0, "balance_centavos": 33.0, "direction": refund, "revision": float64(rev)})
			check("UNDATED", refund, "33")
			last := flow("REFUND", 33)
			last["reference"] = "SYNTHETIC-277-LAST"
			write(fiscalCashRecord, last)
			wantFields(t, x.fiscalAccount(t, id), fiscalBody{"state": "CANCELLED", "balance_centavos": 0.0, "revision": float64(rev + 1)})
			check("", "", "0")
			if kind == "CUSTOMER_RETURN" {
				months := x.call(t, x.finance, accountantIncome, fiscalBody{"from": month, "to": month}, 200, "", "")
				wantFields(t, months["total"].(fiscalBody), fiscalBody{"gross_revenue_centavos": "100", "returned_centavos": "100", "revenue_centavos": "0", "cost_centavos": "0"})
			}
		})
	}
}

// A settlement may win the lock first and then become a partial refund.
// If the return wins, the old settlement revision must fail without a flow.
func TestFiscalReturnCashRace(t *testing.T) {
	x := expenseSplitFixture(t)
	for _, kind := range []string{"CUSTOMER_RETURN", "SUPPLIER_RETURN"} {
		t.Run(kind, func(t *testing.T) {
			source, entryKind, stock, side, refund := "PURCHASE", "SALE", 2, "IN", "OUT"
			if kind == "SUPPLIER_RETURN" {
				entryKind, stock, side, refund = source, 1, "OUT", "IN"
			} else {
				x.fiscalEntry(t, fiscalBody{"kind": source, "sku": kind, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 100})
			}
			id := x.fiscalEntry(t, fiscalBody{"kind": entryKind, "sku": kind, "unit": "UN", "quantity_milli": 3000, "amount_centavos": 100})
			back := quantityReturn(t, kind, id, 1000, stock)
			pay := fiscalCommand(t, fiscalBody{"kind": "SETTLE", "entry_id": id, "revision": 1, "amount_centavos": 100, "method": "PIX", "reference": "SYNTHETIC-" + kind})
			count := x.race(t, [2]any{fiscalPost, back}, [2]any{fiscalCashRecord, pay})
			got := x.fiscalAccount(t, id)
			if count[200] == 2 {
				wantFields(t, got, fiscalBody{"revision": 3.0, "direction": refund, "paid_centavos": 100.0, "balance_centavos": 33.0, "due_centavos": 67.0})
			} else if count[200] == 1 && count[409] == 1 {
				wantFields(t, got, fiscalBody{"revision": 2.0, "direction": side, "paid_centavos": 0.0, "balance_centavos": 67.0, "due_centavos": 67.0})
			} else {
				t.Fatal("unexpected responses to simultaneous settlement and return", count)
			}
		})
	}
}
