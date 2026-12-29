//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"reflect"
	"testing"
)

// B-BR-FIS-033. Exercise both transports against the same paid fixture.
func TestFiscalStockHistory(t *testing.T) { runFiscalBilling(t, "stock") }

func (x splitFixture) testStockHistory(t *testing.T) {
	t.Helper()
	type obj = map[string]any
	const (
		sku    = "MESA-01"
		action = "stock/history"
		path   = "/fiscal/" + action
	)
	post := func(command obj) string {
		t.Helper()
		id := onboardingID(t)
		command["schema_version"], command["operation_id"] = 1, id
		x.call(t, x.owner, "/fiscal/entries/post", command, 200, "", "")
		return id
	}
	goods := func(kind string, q, amount int) string {
		return post(obj{"kind": kind, "sku": sku, "unit": "UN", "quantity_milli": q, "amount_centavos": amount})
	}
	goods("PURCHASE", 3000, 300)
	sale := goods("SALE", 1000, 250)
	goods("PURCHASE", 1000, 700)
	ret := post(obj{"kind": "RETURN", "original_id": sale})
	wd := post(obj{"kind": "WITHDRAWAL", "sku": sku, "unit": "UN", "quantity_milli": 1000})
	post(obj{"kind": "REVERSAL", "original_id": wd})
	for i := 6; i < 53; i++ {
		post(obj{"kind": "COUNT", "sku": sku, "unit": "UN", "expected_revision": i, "quantity_milli": 4000})
	}
	post(obj{"kind": "SERVICE", "amount_centavos": 10000})
	post(obj{"kind": "PURCHASE", "sku": "OTHER", "unit": "L", "quantity_milli": 1, "amount_centavos": 1})
	q := obj{"sku": sku, "revision": 53}
	x.call(t, x.as(t, "DRIVER", "ORG"), path, q, 403, "FORBIDDEN", "fiscal.ledger.manage")
	other := secondCheckoutCompany(t, x)
	other.call(t, other.owner, path, q, 404, "NOT_FOUND", "")
	x.call(t, x.owner, path, obj{"sku": "", "revision": 1}, 400, "MALFORMED", "")
	x.call(t, x.owner, path, obj{"sku": "mesa", "revision": 1}, 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, path, obj{"sku": sku, "revision": 0}, 422, "VALIDATION_FAILED", "")
	x.call(t, x.owner, path, obj{"sku": sku, "revision": 54}, 404, "NOT_FOUND", "")
	x.call(t, x.owner, path, obj{"sku": sku, "revision": 1, "cursor": ""}, 400, "MALFORMED", "")
	page := func(body obj) obj {
		t.Helper()
		data := x.call(t, x.finance, path, body, 200, "", "")
		if len(data) != 10 || data["sku"] != sku || data["unit"] != "UN" || data["revision"] != float64(53) {
			t.Fatal("wrong inventory scope")
		}
		return x.valid(t, "EnterpriseFiscalStockHistory", data)
	}
	first := page(q)
	rows := first["movements"].([]any)
	if first["more"] != true || first["closing_quantity_milli"] != float64(4000) || first["closing_value_centavos"] != float64(1000) ||
		first["opening_quantity_milli"] != float64(3000) || first["opening_value_centavos"] != float64(900) || len(rows) != 50 {
		t.Fatal("wrong first page balances")
	}
	for i, raw := range rows {
		item := raw.(obj)
		if len(item) != 14 || item["revision"] != float64(53-i) {
			t.Fatal("unordered stock history")
		}
	}
	last := rows[49].(obj)
	if last["kind"] != "RETURN" || last["operation_id"] != ret || last["original_id"] != sale || last["cost_centavos"] != float64(-100) || last["value_delta_centavos"] != float64(100) ||
		rows[47].(obj)["expense_centavos"] != float64(-250) {
		t.Fatal("correction cost was recalculated")
	}
	more := maps.Clone(q)
	more["cursor"] = first["next_cursor"]
	for key, value := range (obj{"sku": "OTHER", "revision": 52, "cursor": "bad"}) {
		bad := maps.Clone(more)
		bad[key] = value
		x.call(t, x.finance, path, bad, 400, "MALFORMED", "")
	}
	x.call(t, x.owner, path, more, 400, "MALFORMED", "")
	other.call(t, other.owner, path, more, 400, "MALFORMED", "")
	body, err := json.Marshal(obj{"schema_version": 1, "operation_id": onboardingID(t), "kind": "PURCHASE", "sku": sku, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 500})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", deviceTestOrigin+x.base+"/fiscal/entries/post", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", deviceTestOrigin)
	req.AddCookie(x.owner.cookie)
	req.Header.Set("X-CSRF", x.owner.csrf)
	written := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		x.router.ServeHTTP(w, req)
		written <- w.Code
		close(written)
	}()
	defer func() { <-written }()
	second := page(more)
	if <-written != 200 {
		t.Fatal("competing purchase did not commit")
	}
	if second["more"] != false || second["next_cursor"] != "" || second["opening_value_centavos"] != float64(0) ||
		second["closing_quantity_milli"] != first["opening_quantity_milli"] || second["closing_value_centavos"] != first["opening_value_centavos"] ||
		len(second["movements"].([]any)) != 3 || second["movements"].([]any)[1].(obj)["operation_id"] != sale {
		t.Fatal("unstable historical page")
	}
	repeat := page(q)
	delete(repeat, "next_cursor")
	delete(first, "next_cursor")
	if !reflect.DeepEqual(first, repeat) {
		t.Fatal("concurrent purchase rewrote history")
	}
	reader := x.integration(t, "ledger.read")
	peer := x.integration(t, "ledger.read")
	writer := x.integration(t, "ledger.write")
	writer.check(t, writer.sign(t, action, q, 0), 403, "FORBIDDEN", 0)
	reader.check(t, reader.sign(t, action, more, 0), 400, "MALFORMED", 0)
	reader.check(t, reader.sign(t, action, obj{"sku": "ABSENT", "revision": 1}, 0), 404, "NOT_FOUND", 0)
	signed := reader.sign(t, action, q, 0)
	reused := reader.sign(t, action, q, 0)
	reused.Header.Set("Authorization", signed.Header.Get("Authorization"))
	machine := reader.check(t, signed, 200, "", 1)
	reader.check(t, reused, 409, "CONFLICT", 0)
	if !reflect.DeepEqual(machine["movements"], rows) {
		t.Fatal("machine movement drift")
	}
	more["cursor"] = machine["next_cursor"]
	peer.check(t, peer.sign(t, action, more, 0), 400, "MALFORMED", 0)
	x.call(t, x.finance, path, more, 400, "MALFORMED", "")
	if !reflect.DeepEqual(reader.check(t, reader.sign(t, action, more, 0), 200, "", 2), second) {
		t.Fatal("machine page drift")
	}
	x.clients(t, 2, true)
}
