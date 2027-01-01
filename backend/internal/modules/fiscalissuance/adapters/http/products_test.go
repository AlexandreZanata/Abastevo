package http

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestProductContract(t *testing.T) {
	const id = "7b0e2a54-0000-4000-8000-000000002301"
	const sku = `{"sku":"FILTRO-01"}`
	const draft = `{"draft_id":"` + id + `"}`
	const save = `{"schema_version":1,"operation_id":"` + id + `","sku":"FILTRO-01","expected_revision":0,"profile":{"description":"Teste fiscal","ncm":"01012100","origin":"0","gtin":"SEM GTIN","cest":""}}`
	for _, v := range []string{sku, draft} {
		var input productRead
		if httpapi.DecodeJSON([]byte(v), &input) != nil {
			t.Fatal("read failed")
		}
	}
	for _, v := range []string{"{}", "null", `{"sku":null}`, `{"SKU":"X"}`, `{"sku":"X","draft_id":""}`, `{"sku":"A","sku":"B"}`, `{"sku":"X","revision":1}`} {
		if httpapi.DecodeJSON([]byte(v), new(productRead)) == nil {
			t.Fatal("malformed lookup accepted")
		}
	}
	var cmd productSave
	if httpapi.DecodeJSON([]byte(save), &cmd) != nil || !cmd.Profile.Valid() || cmd.ExpectedRevision != 0 || strings.Contains(fmt.Sprintf("%#v", cmd), "Teste fiscal") {
		t.Fatal("save failed")
	}
	for _, bad := range [][2]string{{"expected_revision", "revision"}, {`"expected_revision":0,`, ""}, {`"expected_revision":0`, `"expected_revision":null`}, {"origin", "Origin"}, {`"origin":"0"`, `"origin":0`}, {`"cest":""`, `"cest":null`}, {`,"cest":""`, ""}, {`"cest":""`, `"cest":"","cfop":"5102"`}, {`"profile":{`, `"profile":{"gtin":"SEM GTIN",`}, {"Teste fiscal", strings.Repeat("A", 8192)}} {
		if httpapi.DecodeJSON([]byte(strings.Replace(save, bad[0], bad[1], 1)), new(productSave)) == nil {
			t.Fatal("malformed save accepted", bad[0])
		}
	}
}
