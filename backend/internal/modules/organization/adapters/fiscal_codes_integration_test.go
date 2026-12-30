//go:build integration

package adapters_test

import (
	"reflect"
	"strings"
	"testing"
)

const fiscalCodes = "/fiscal/codes/search"

// B-BR-FIS-269. The tables are public, the search is not: it belongs to the
// Fiscal workspace of one company and leaves no trace of the query.
func TestFiscalCodeSearch(t *testing.T) {
	x := expenseSplitFixture(t)
	driver, other := x.as(t, "DRIVER", "ORG"), secondCheckoutCompany(t, x)
	before := matrixPrivateState(t, x.deviceFixtureState)
	ask := func(table, query string) map[string]any { return map[string]any{"table": table, "query": query} }
	for _, person := range []matrixPerson{x.owner, x.finance} {
		out := x.valid(t, "EnterpriseFiscalCodeCandidates", x.call(t, person, fiscalCodes, ask("NATIONAL_SERVICE", "restauracao motores"), 200, "", ""))
		list := out["candidates"].([]any)
		if len(list) != 1 || list[0].(map[string]any)["code"] != "140101" || out["currency"] != "UNCONFIRMED" || out["more"] != false {
			t.Fatal("unexpected candidates", len(list))
		}
	}
	wide := x.valid(t, "EnterpriseFiscalCodeCandidates", x.call(t, x.owner, fiscalCodes, ask("IBGE_CITY", "sao"), 200, "", ""))
	if len(wide["candidates"].([]any)) != 20 || wide["more"] != true {
		t.Fatal("unbounded search")
	}
	none := x.valid(t, "EnterpriseFiscalCodeCandidates", x.call(t, x.owner, fiscalCodes, ask("NBS", "zzzz"), 200, "", ""))
	if !reflect.DeepEqual(none["candidates"], []any{}) {
		t.Fatal("no match must be an empty list")
	}
	x.call(t, driver, fiscalCodes, ask("NBS", "motor"), 403, "FORBIDDEN", "fiscal.ledger.manage")
	for _, body := range []map[string]any{ask("NCM", "motor"), ask("NBS", "a"), ask("NBS", " motor"), ask("NBS", strings.Repeat("x", 81))} {
		x.call(t, x.owner, fiscalCodes, body, 422, "VALIDATION_FAILED", "")
	}
	x.call(t, x.owner, fiscalCodes, map[string]any{"table": "NBS"}, 400, "MALFORMED", "")
	extra := ask("NBS", "motor")
	extra["org_id"] = x.scope.OrgID().String()
	x.call(t, x.owner, fiscalCodes, extra, 400, "MALFORMED", "")
	// A session of another company cannot use the path of this one.
	x.call(t, other.owner, fiscalCodes, ask("NBS", "motor"), 404, "NOT_FOUND", "")
	if matrixPrivateState(t, x.deviceFixtureState) != before {
		t.Fatal("a search changed private state")
	}
}
