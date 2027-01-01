//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
)

const (
	productReadPath = "/fiscal/products/read"
	productSavePath = "/fiscal/products/save"
	productSKU      = "FILTRO-01"
)

type productBody = map[string]any

func productCommand(t *testing.T, revision int, description string) productBody {
	t.Helper()
	return productBody{"schema_version": 1, "operation_id": onboardingID(t), "sku": productSKU, "expected_revision": revision,
		"profile": productBody{"description": description, "origin": "0", "ncm": "84212300", "gtin": "SEM GTIN", "cest": ""}}
}
func stockForProduct(t *testing.T, x splitFixture, kind string, qty, amount int) string {
	t.Helper()
	id := onboardingID(t)
	x.call(t, x.finance, fiscalPost, productBody{"schema_version": 1, "operation_id": id, "kind": kind, "amount_centavos": amount, "quantity_milli": qty, "unit": "UN", "sku": productSKU}, 200, "", "")
	return id
}
func productView(t *testing.T, x splitFixture, body productBody) productBody {
	t.Helper()
	v := x.call(t, x.owner, productReadPath, body, 200, "", "")
	x.valid(t, "EnterpriseFiscalProduct", v)
	if v["sku"] != productSKU || v["unit"] != "UN" || v["issuance"] != "BLOCKED" {
		t.Fatal("wrong product or issuance state")
	}
	return v
}

func TestFiscalProductControl(t *testing.T) {
	x := expenseSplitFixture(t)
	sku := productBody{"sku": productSKU}
	cmd := productCommand(t, 0, "Filtro & óleo (teste)")
	x.call(t, x.owner, productReadPath, sku, 404, "NOT_FOUND", "")
	x.call(t, x.owner, productSavePath, cmd, 404, "NOT_FOUND", "")
	stockForProduct(t, x, "PURCHASE", 3000, 5400)
	first := productView(t, x, sku)
	if first["revision"] != float64(0) || first["status"] != "MISSING" || len(first) != 5 {
		t.Fatal("implicit declaration")
	}
	driver := x.as(t, "DRIVER", "ORG")
	x.call(t, driver, productReadPath, sku, 403, "FORBIDDEN", "fiscal.ledger.manage")
	x.call(t, driver, productSavePath, cmd, 403, "FORBIDDEN", "fiscal.ledger.manage")
	for _, header := range []string{"Origin", "X-CSRF", "Cookie"} {
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+productSavePath, cmd, 401, "UNAUTHENTICATED", "", func(r *http.Request) { r.Header.Del(header) })
	}
	for k, v := range (productBody{"sku": "x", "expected_revision": -1}) {
		bad := maps.Clone(cmd)
		bad[k] = v
		x.call(t, x.owner, productSavePath, bad, 422, "VALIDATION_FAILED", "")
	}
	for k, v := range (productBody{"origin": "9", "ncm": "1234", "gtin": "00000018", "description": " x", "cest": "0000000"}) {
		bad := maps.Clone(cmd)
		fields := maps.Clone(cmd["profile"].(productBody))
		fields[k] = v
		bad["profile"] = fields
		x.call(t, x.owner, productSavePath, bad, 422, "VALIDATION_FAILED", "")
	}
	for _, invalid := range []productBody{{"sku": productSKU, "draft_id": onboardingID(t)}, {"unit": "UN"}, {"sku": productSKU, "org_id": onboardingID(t)}} {
		x.call(t, x.owner, productReadPath, invalid, 400, "MALFORMED", "")
	}
	for _, replayed := range []bool{false, true} {
		v := x.call(t, x.owner, productSavePath, cmd, 200, "", "")
		if v["operation_id"] != cmd["operation_id"] || v["replayed"] != replayed {
			t.Fatal("unexpected save result")
		}
	}
	bad := maps.Clone(cmd)
	bad["profile"] = productCommand(t, 0, "Substituído")["profile"]
	x.call(t, x.owner, productSavePath, bad, 409, "OPERATION_ID_REUSED", "")
	x.call(t, x.owner, productSavePath, productCommand(t, 0, "Stale"), 409, "CONFLICT", "")
	current := productView(t, x, sku)
	if !reflect.DeepEqual(current["ncm_reference"], productBody{"edition": "2026-12-10", "listed": true}) {
		t.Fatal("missing snapshot reference")
	}
	if current["revision"] != float64(1) || current["status"] != "DECLARED" || !reflect.DeepEqual(current["profile"], cmd["profile"]) {
		t.Fatal("wrong first revision")
	}
	other := secondCheckoutCompany(t, x)
	other.call(t, other.owner, productReadPath, sku, 404, "NOT_FOUND", "")
	other.finance = other.as(t, "FINANCE", "ORG")
	stockForProduct(t, other, "PURCHASE", 1000, 2500)
	if productView(t, other, sku)["status"] != "MISSING" {
		t.Fatal("cross-company profile")
	}
	for _, model := range []string{"55", "65"} {
		sale := stockForProduct(t, x, "SALE", 1500, 6300)
		draft := onboardingID(t)
		x.call(t, x.owner, "/fiscal/drafts/create", productBody{"sale_id": sale, "schema_version": 1, "model": model, "operation_id": draft}, 200, "", "")
		lookup := productBody{"draft_id": draft}
		x.call(t, x.finance, fiscalCashRecord, productBody{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "kind": "SETTLE", "entry_id": sale, "amount_centavos": 100, "method": "CASH", "reference": "TEST-" + model}, 200, "", "")
		other.call(t, other.owner, productReadPath, lookup, 404, "NOT_FOUND", "")
		v := productView(t, x, lookup)
		expected := productBody{"draft_id": draft, "sale_id": sale, "model": model, "quantity_milli": float64(1500), "amount_centavos": float64(6300)}
		if !reflect.DeepEqual(v["draft"], expected) || !reflect.DeepEqual(v["profile"], current["profile"]) {
			t.Fatal("failed goods binding")
		}
		if model == "65" {
			next := productCommand(t, 1, "Filtro revisado")
			next["profile"].(productBody)["gtin"] = "00000017"
			next["profile"].(productBody)["ncm"] = "01234567"
			x.call(t, x.finance, productSavePath, next, 200, "", "")
			v = productView(t, x, lookup)
			if !reflect.DeepEqual(v["draft"], expected) || v["revision"] != float64(2) || !reflect.DeepEqual(v["profile"], next["profile"]) {
				t.Fatal("sale or current version changed")
			}
			if !reflect.DeepEqual(v["ncm_reference"], productBody{"edition": "2026-12-10", "listed": false}) {
				t.Fatal("unknown NCM appeared in the snapshot")
			}
			if x.call(t, x.owner, productSavePath, cmd, 200, "", "")["replayed"] != true || productView(t, x, sku)["revision"] != float64(2) {
				t.Fatal("late replay changed newer version")
			}
			x.call(t, x.finance, fiscalPost, productBody{"schema_version": 1, "operation_id": onboardingID(t), "kind": "RETURN", "original_id": sale}, 200, "", "")
			x.call(t, x.owner, productReadPath, lookup, 404, "NOT_FOUND", "")
		}
	}
	if _, err := x.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE id=$1`, x.owner.session); err != nil {
		t.Fatal("age owner proof")
	}
	x.call(t, x.owner, productSavePath, productCommand(t, 2, "Stale"), 401, "FRESH_AUTH_REQUIRED", "")
	if productView(t, x, sku)["revision"] != float64(2) {
		t.Fatal("stale proof changed product")
	}
}

func TestFiscalProductConcurrent(t *testing.T) {
	x := expenseSplitFixture(t)
	stockForProduct(t, x, "PURCHASE", 1000, 100)
	var wg sync.WaitGroup
	start := make(chan struct{})
	responses := make(chan int, 2)
	for _, person := range []matrixPerson{x.owner, x.finance} {
		raw, err := json.Marshal(productCommand(t, 0, "Concorrente"))
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+productSavePath, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", person.csrf)
		r.AddCookie(person.cookie)
		wg.Go(func() { <-start; w := httptest.NewRecorder(); x.router.ServeHTTP(w, r); responses <- w.Code })
	}
	close(start)
	wg.Wait()
	close(responses)
	codes := map[int]int{}
	for status := range responses {
		codes[status]++
	}
	if codes[200] != 1 || codes[409] != 1 {
		t.Fatal("concurrent declarations", codes)
	}
	next := productCommand(t, 1, "Nova versão")
	for range 4 {
		wg.Go(func() { x.call(t, x.owner, productSavePath, next, 200, "", "") })
	}
	wg.Wait()
	var versions, events int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_fiscal_products WHERE org_id=$1),(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.product.declared')`, x.scope.OrgID().String()).Scan(&versions, &events); err != nil || versions != 2 || events != 2 {
		t.Fatal("orphan audit or declaration", versions, events, err)
	}
}
