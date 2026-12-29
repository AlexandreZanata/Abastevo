package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

const (
	testReference = "BATCH-TEST-987654"
	testLine      = `"reference":"` + testReference + `","direction":"OUT","amount_centavos":1`
	testIDs       = `"entry_id":"7b0e2a54-0000-4000-8000-000000005201","original_id":"7b0e2a54-0000-4000-8000-000000005202","revision":3`
	testBatch     = `{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005203","lines":[{`
)

func TestStatementRequests(t *testing.T) {
	const compare = `{"lines":[{` + testLine + `}]}`
	const reconcile = testBatch + testLine + "," + testIDs + `}]}`
	var preview statementCompare
	var record statementReconcile
	if httpapi.DecodeJSON([]byte(compare), &preview) != nil || httpapi.DecodeJSON([]byte(reconcile), &record) != nil ||
		preview.MaxRequestBytes() != 8192 || record.MaxRequestBytes() != 8192 || record.Revision != nil || len(record.Lines) != 1 || record.Lines[0].Revision != 3 || record.Lines[0].Reference != testReference {
		t.Fatal("invalid wire shape")
	}
	for _, value := range []any{preview, record, record.Lines[0]} {
		raw, err := json.Marshal(value)
		if err != nil || strings.Contains(string(raw), testReference) || strings.Contains(fmt.Sprintf("%v %+v %#v", value, value, value), testReference) {
			t.Fatal("private reference exposed")
		}
	}
	for i, bad := range []string{
		reconcile, `{"lines":null}`, `{"lines":[]}`, `{"lines":[null]}`,
		strings.Replace(compare, "reference", "Reference", 1), strings.Replace(compare, "OUT", "out", 1),
		strings.Replace(compare, "lines", "Lines", 1), strings.Replace(compare, "OUT", "", 1),
		strings.Replace(compare, ":1}", ":1.0}", 1), strings.Replace(compare, ":1}", ":0}", 1),
		strings.Replace(compare, ":1}", ":1000000000001}", 1), strings.Replace(compare, testReference, "A", 1),
		strings.Replace(compare, testReference, "ALIAS=123", 1),
		strings.Replace(compare, "}]}", `,"entry_id":""}]}`, 1),
		strings.Replace(compare, "}]}", `,"revision":null}]}`, 1),
		strings.Replace(compare, "}]}", `,"file":"x"}]}`, 1),
		strings.Replace(compare, "}]}", `,"direction":"IN"}]}`, 1),
		strings.Replace(compare, "}]}", `},{`+testLine+`}]}`, 1),
		strings.Replace(compare, "[", "["+strings.Repeat(" ", client.MaxBody), 1),
	} {
		if httpapi.DecodeJSON([]byte(bad), new(statementCompare)) == nil {
			t.Errorf("comparison accepted case %d", i)
		}
	}
	for i, bad := range []string{compare,
		strings.Replace(reconcile, "lines", `revision":1,"lines`, 1),
		strings.Replace(reconcile, "lines", `family_id":"","lines`, 1),
		strings.Replace(reconcile, "entry_id", "Entry_ID", 1),
		strings.Replace(reconcile, "5202", "5201", 1), strings.Replace(reconcile, "5202", "520x", 1),
		strings.Replace(reconcile, "3}", "0}", 1), strings.Replace(reconcile, "3}", "9007199254740992}", 1),
		strings.Replace(reconcile, "3}", "null}", 1), strings.Replace(reconcile, "3}", "3.0}", 1),
		strings.Replace(reconcile, "3}", `3,"revision":3}`, 1),
		strings.Replace(reconcile, "[", "["+strings.Repeat(" ", client.MaxBody), 1),
		testBatch + testLine + "}]}",
	} {
		if httpapi.DecodeJSON([]byte(bad), new(statementReconcile)) == nil {
			t.Errorf("confirmation accepted case %d", i)
		}
	}
	for _, path := range []string{"cash/compare", reconcilePath} {
		if client.RequiredScope(path) != "" {
			t.Fatal("statement route admitted by machine scope")
		}
	}
}

func TestStatementLines(t *testing.T) {
	var decoded statementReconcile
	if httpapi.DecodeJSON([]byte(testBatch+testLine+","+testIDs+`}]}`), &decoded) != nil {
		t.Fatal("fixture")
	}
	first := decoded.Lines[0]
	second := first
	second.Reference = "BATCH-2"
	two := []app.StatementLine{first, second}
	if app.ValidStatement(two, true) {
		t.Fatal("duplicate payment")
	}
	two[1].OriginalID = "7b0e2a54-0000-4000-8000-000000005205"
	if !app.ValidStatement(two, true) {
		t.Fatal("two payments on the same position")
	}
	two[1].Revision++
	if app.ValidStatement(two, true) {
		t.Fatal("two simultaneous versions")
	}
	if app.ValidStatement(decoded.Lines, false) {
		t.Fatal("reviewed IDs in compare")
	}
}
