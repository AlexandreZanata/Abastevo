//go:build integration

package adapters_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// B-BR-FIS-044. An exact balance lookup uses the latest ledger revision,
// independently of a product declaration or a frozen inventory overview.
func TestFiscalStockLookup(t *testing.T) { runFiscalBilling(t, "stock_lookup") }

func (x splitFixture) testStockLookup(t *testing.T) {
	t.Helper()
	type obj = map[string]any
	const action = "stock/read"
	const path = "/fiscal/" + action
	query := obj{"sku": productSKU}
	reader := x.integration(t, "ledger.read")
	writer := x.integration(t, "ledger.write", "cash.read")
	writer.check(t, writer.sign(t, action, query, 0), 403, "FORBIDDEN", 0)
	x.call(t, x.as(t, "DRIVER", "ORG"), path, query, 403, "FORBIDDEN", "fiscal.ledger.manage")
	for _, header := range []string{"Cookie", "Origin", "X-CSRF"} {
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+path, query, 401, "UNAUTHENTICATED", "",
			func(r *http.Request) { r.Header.Del(header) })
	}
	privateAndSignedError := func(body any, status int, code string) {
		t.Helper()
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+path, body, status, code, "", nil)
		reader.check(t, reader.sign(t, action, body, 0), status, code, 0)
	}
	before := statementSnapshot(t, x)
	privateAndSignedError(query, 404, "NOT_FOUND")
	for _, bad := range []any{obj{}, obj{"sku": ""}, obj{"sku": nil}, obj{"sku": 1}, obj{"SKU": productSKU},
		obj{"sku": productSKU, "revision": 1}, obj{"sku": productSKU, "cursor": ""},
		json.RawMessage(`{"sku":"FILTRO-01","sku":"OTHER"}`)} {
		privateAndSignedError(bad, 400, "MALFORMED")
	}
	for _, sku := range []string{"filtro-01", " FILTRO-01", "FILTRO-01 ", "FILTRO-*", strings.Repeat("Z", 41)} {
		privateAndSignedError(obj{"sku": sku}, 422, "VALIDATION_FAILED")
	}
	// At 8192 bytes this is a well-formed object with an invalid code. The
	// first excess byte must be rejected before domain validation.
	const overhead = len(`{"sku":""}`)
	privateAndSignedError(obj{"sku": strings.Repeat("X", 8192-overhead)}, 422, "VALIDATION_FAILED")
	privateAndSignedError(obj{"sku": strings.Repeat("X", 8193-overhead)}, 400, "MALFORMED")
	if statementSnapshot(t, x) != before {
		t.Fatal("refused lookup allocated a balance or an audit receipt")
	}
	x.clients(t, 0, true)

	stockForProduct(t, x, "PURCHASE", 4000, 1237)
	for rev := range 2 {
		x.call(t, x.owner, productSavePath, productCommand(t, rev, fmt.Sprintf("Synthetic filter %d", rev)), 200, "", "")
	}
	// Sort one hundred other SKUs ahead of this balance. The original
	// purchase is also outside the overview's recent entries window.
	for i := range 100 {
		x.call(t, x.finance, fiscalPost, obj{"schema_version": 1, "operation_id": onboardingID(t),
			"kind": "PURCHASE", "sku": fmt.Sprintf("A-%03d", i), "unit": "L",
			"quantity_milli": 1000, "amount_centavos": 1}, 200, "", "")
	}
	overview := func(cursor string) obj {
		t.Helper()
		return x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", obj{"cursor": cursor}, 200, "", ""))
	}
	first := overview("")
	if first["more"] != true || len(first["items"].([]any)) != 100 {
		t.Fatal("inventory did not cross the overview boundary")
	}
	for _, item := range first["items"].([]any) {
		if item.(obj)["sku"] == productSKU {
			t.Fatal("lookup fixture is on the first page")
		}
	}
	privateAndSignedError(obj{"sku": "FILTRO"}, 404, "NOT_FOUND")
	other := secondCheckoutCompany(t, x)
	other.call(t, other.owner, path, query, 404, "NOT_FOUND", "")
	foreign := reader
	foreign.org = other.scope.OrgID().String()
	foreign.check(t, foreign.sign(t, action, query, 0), 401, "UNAUTHORIZED", 0)
	// Every valid response has exactly the five public fields of a private
	// inventory item. No product metadata, actor, pricing plan or entry ID.
	lookup := func(revision, quantity, value, used int) obj {
		t.Helper()
		want := obj{"sku": productSKU, "unit": "UN", "quantity_milli": float64(quantity),
			"value_centavos": float64(value), "revision": float64(revision)}
		portal := x.valid(t, "EnterpriseFiscalItem", x.call(t, x.finance, path, query, 200, "", ""))
		signed := reader.sign(t, action, query, 0)
		duplicate := reader.sign(t, action, query, 0)
		duplicate.Header.Set("Authorization", signed.Header.Get("Authorization"))
		machine := reader.check(t, signed, 200, "", used)
		if !reflect.DeepEqual(portal, want) || !reflect.DeepEqual(machine, want) {
			t.Fatal("wrong SKU, value, ledger revision or private fields in a balance")
		}
		reader.check(t, duplicate, 409, "CONFLICT", 0)
		return portal
	}
	original := lookup(1, 4000, 1237, 1)
	stockForProduct(t, x, "SALE", 4000, 1800)
	empty := lookup(2, 0, 0, 2)
	older := overview(first["next_cursor"].(string))
	if !reflect.DeepEqual(older["items"], []any{original}) {
		t.Fatal("current lookup rewrote the old inventory traversal")
	}
	history := x.call(t, x.owner, "/fiscal/stock/history", obj{"sku": empty["sku"], "revision": empty["revision"]}, 200, "", "")
	if history["closing_quantity_milli"] != empty["quantity_milli"] || history["closing_value_centavos"] != empty["value_centavos"] ||
		len(history["movements"].([]any)) != 2 {
		t.Fatal("depleted balance cannot open its exact stock card")
	}
	stockForProduct(t, x, "PURCHASE", 5000, 2000)
	restocked := lookup(3, 5000, 2000, 3)
	// Valid whitespace also counts toward the private route's wire limit.
	body := `{"sku":"FILTRO-01"}`
	for n, want := range map[int]int{8192: 200, 8193: 400} {
		response := matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+path, query, want, "MALFORMED", "", func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader(body + strings.Repeat(" ", n-len(body))))
			r.ContentLength = int64(n)
		})
		if want == 200 && !reflect.DeepEqual(response, restocked) {
			t.Fatal("boundary-size exact lookup returned a different item")
		}
	}

	// Both counts use the same balance that the operator reviewed. The
	// loser cannot apply an absolute quantity to a later stock revision.
	count := func(q int) obj {
		return obj{"operation_id": onboardingID(t), "schema_version": 1, "kind": "COUNT",
			"sku": restocked["sku"], "unit": restocked["unit"], "expected_revision": restocked["revision"], "quantity_milli": q}
	}
	type result struct{ status, quantity int }
	start, results := make(chan struct{}), make(chan result, 2)
	for i, actor := range []matrixPerson{x.owner, x.finance} {
		q := 3000 + i*1000
		cmd := count(q)
		go func() {
			<-start
			results <- result{matrixCallStatus(t, x.deviceFixtureState, x.router, actor, x.base+fiscalPost, cmd), q}
		}()
	}
	close(start)
	winner, loser := <-results, <-results
	if winner.status != 200 {
		winner, loser = loser, winner
	}
	if winner.status != 200 || loser.status != 409 {
		t.Fatal("concurrent counts failed to fence a stale stock revision")
	}
	writer.check(t, writer.sign(t, "entries/post", count(2000), 0), 409, "STOCK_CHANGED", 0)
	current := lookup(4, winner.quantity, winner.quantity*2/5, 4)
	x.clients(t, 4, true)

	// The last successful read consumes the final unit, after which even a
	// miss is stopped before the lookup. Portal reads remain unmetered.
	tag, err := x.f.Admin.Exec(t.Context(), "UPDATE org_fiscal_usage SET used=24999 WHERE org_id=$1 AND used=4", reader.org)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("set the disposable subscription's final unit")
	}
	last := reader.check(t, reader.sign(t, action, query, 0), 200, "", 25000)
	reader.check(t, reader.sign(t, action, query, 0), 429, "QUOTA_EXCEEDED", 0)
	reader.check(t, reader.sign(t, action, obj{"sku": "ABSENT"}, 0), 429, "QUOTA_EXCEEDED", 0)
	if !reflect.DeepEqual(last, current) || !reflect.DeepEqual(current, x.call(t, x.owner, path, query, 200, "", "")) {
		t.Fatal("quota changed the latest committed stock position")
	}
	x.revoke(t, reader)
	reader.check(t, reader.sign(t, action, query, 0), 401, "UNAUTHORIZED", 0)
	x.clients(t, 25000, true)
	var consistent bool
	err = x.f.Admin.QueryRow(t.Context(), `SELECT count(*)=5 AND bool_and(action='stock/read' AND charged AND operation_id IS NULL)
		AND (SELECT count(*) FROM org_fiscal_entries WHERE org_id=$1 AND sku=$2)=4
		FROM org_fiscal_requests WHERE org_id=$1`, reader.org, productSKU).Scan(&consistent)
	if err != nil || !consistent {
		t.Fatal("lookup wrote stock, charged a refusal, or lost a signed read")
	}
}
