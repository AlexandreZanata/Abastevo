//go:build integration

package adapters_test

import (
	"fmt"
	"maps"
	"reflect"
	"testing"
)

// B-BR-FIS-043. Each signed page costs one successful read. Actor, client
// and filter changes cannot reuse a cursor or consume a paid read.
func TestFiscalMachineMovements(t *testing.T) { runFiscalBilling(t, "movements") }

func (x splitFixture) testMachineMovements(t *testing.T) {
	t.Helper()
	type obj = map[string]any
	const action = "cash/movements"
	const path = "/fiscal/" + action
	var month string
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT to_char(clock_timestamp() AT TIME ZONE time_zone,'YYYY-MM') FROM organizations WHERE org_id=$1", x.scope.OrgID().String()).Scan(&month); err != nil {
		t.Fatal(err)
	}
	sale := onboardingID(t)
	x.call(t, x.owner, fiscalPost, obj{"operation_id": sale, "schema_version": 1, "kind": "SERVICE", "amount_centavos": 5100}, 200, "", "")
	for i := 1; i <= 51; i++ {
		x.call(t, x.finance, fiscalCashRecord, obj{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": sale, "kind": "SETTLE",
			"amount_centavos": 100, "method": "PIX", "revision": i, "reference": fmt.Sprintf("TEST-MOVEMENT-%03d", i)}, 200, "", "")
	}
	filters := obj{"month": month, "method": "PIX", "direction": "IN", "status": "PENDING"}
	c := x.integration(t, "cash.read")
	other := x.integration(t, "cash.read")
	wrong := x.integration(t, "ledger.read", "schedule.read", "cash.write")
	wrong.check(t, wrong.sign(t, action, filters, 0), 403, "FORBIDDEN", 0)
	c.check(t, c.sign(t, action, obj{"month": month, "status": ""}, 0), 400, "MALFORMED", 0)
	c.check(t, c.sign(t, action, obj{"month": month, "direction": "ALL"}, 0), 422, "VALIDATION_FAILED", 0)
	private := x.call(t, x.finance, path, filters, 200, "", "")
	page := c.check(t, c.sign(t, action, filters, 0), 200, "", 1)
	if page["more"] != true || page["net_centavos"] != "5100" || page["unmatched"] != float64(51) || len(page["items"].([]any)) != 50 ||
		!reflect.DeepEqual(page["items"], private["items"]) || page["next_cursor"] == private["next_cursor"] {
		t.Fatal("statement scope, totals or cursor isolation")
	}
	next := maps.Clone(filters)
	next["cursor"] = page["next_cursor"]
	other.check(t, other.sign(t, action, next, 0), 400, "MALFORMED", 0)
	x.call(t, x.finance, path, next, 400, "MALFORMED", "")
	for k, v := range (obj{"month": "2000-01", "status": nil, "direction": "OUT", "method": "CASH", "cursor": private["next_cursor"]}) {
		bad := maps.Clone(next)
		if v == nil {
			delete(bad, k)
		} else {
			bad[k] = v
		}
		c.check(t, c.sign(t, action, bad, 0), 400, "MALFORMED", 0)
	}
	last := c.check(t, c.sign(t, action, next, 0), 200, "", 2)
	if last["more"] != false || last["next_cursor"] != "" || len(last["items"].([]any)) != 1 || last["net_centavos"] != "5100" || last["unmatched"] != float64(51) {
		t.Fatal("continuation changed totals or rows")
	}
	x.clients(t, 2, true)
	x.revoke(t, c)
	c.check(t, c.sign(t, action, next, 0), 401, "UNAUTHORIZED", 0)
	x.clients(t, 2, true)
}
