package http

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// B-BR-FIS-230/233/235. Every key is present, exact and not null.
func TestPartyContract(t *testing.T) {
	const id = "7b0e2a54-0000-4000-8000-000000002301"
	const other = "7b0e2a54-0000-4000-8000-000000002302"
	const save = `{"schema_version":1,"operation_id":"` + id + `","privacy_nonce":"` + other + `","party_id":"` + id + `","expected_revision":0,"party":{"role":"CUSTOMER","name":"Ana Teste","document":"","ie_indicator":"9","state_registration":"","street":"","street_number":"","complement":"","district":"","postal_code":"","municipality_code":"","supplier_id":""}}`
	var cmd partySave
	if httpapi.DecodeJSON([]byte(save), &cmd) != nil || !cmd.Valid() || strings.Contains(fmt.Sprintf("%v %#v", cmd, cmd), "Ana Teste") {
		t.Fatal("save failed")
	}
	for _, bad := range [][2]string{{`"privacy_nonce":"` + other + `",`, ""}, {"expected_revision", "revision"}, {`"expected_revision":0`, `"expected_revision":null`},
		{`"document":""`, `"document":null`}, {`"document":"",`, ""}, {`"document"`, `"Document"`}, {`"supplier_id":""`, `"supplier_id":"","phone":"1"`},
		{`"name":"Ana Teste"`, `"name":1`}, {`"party":{`, `"party":{"role":"BOTH",`}, {"Ana Teste", strings.Repeat("A", 8192)}} {
		if !strings.Contains(save, bad[0]) || httpapi.DecodeJSON([]byte(strings.Replace(save, bad[0], bad[1], 1)), new(partySave)) == nil {
			t.Fatal("malformed save accepted", bad[0])
		}
	}
	const head = `{"schema_version":1,"operation_id":"` + id + `",`
	for _, c := range []struct {
		into func() any
		good []string
		bad  []string
	}{
		{func() any { return new(partyList) }, []string{`{}`, `{"role":"SUPPLIER"}`, `{"role":"CUSTOMER","search":"Ana","cursor":"x"}`},
			[]string{`null`, `[]`, `{"role":""}`, `{"search":null}`, `{"Search":"Ana"}`, `{"limit":10}`, `{"search":"a","search":"b"}`}},
		{func() any { return new(partyRead) }, []string{`{"party_id":"` + id + `"}`}, []string{`{}`, `{"party_id":""}`, `{"party_id":null}`, `{"PARTY_ID":"x"}`, `{"party_id":"x","revision":1}`}},
		{func() any { return new(partyDraft) }, []string{`{"draft_id":"` + id + `"}`}, []string{`{}`, `{"draft_id":""}`, `{"party_id":"` + id + `"}`}},
		{func() any { return new(partyErase) }, []string{head + `"party_id":"` + id + `","expected_revision":1}`},
			[]string{head + `"party_id":"` + id + `"}`, head + `"party_id":"` + id + `","expected_revision":1,"reason":"x"}`}},
		{func() any { return new(partyChoose) }, []string{head + `"draft_id":"` + id + `","expected_choice":0}`, head + `"draft_id":"` + id + `","expected_choice":0,"party_id":"` + id + `","party_revision":1}`},
			[]string{head + `"draft_id":"` + id + `"}`, head + `"draft_id":"` + id + `","expected_choice":0,"party_id":"` + id + `"}`, head + `"draft_id":"` + id + `","expected_choice":0,"party_id":null,"party_revision":null}`,
				head + `"draft_id":"` + id + `","expected_choice":0,"party_id":"","party_revision":0}`}},
	} {
		for _, v := range c.good {
			if httpapi.DecodeJSON([]byte(v), c.into()) != nil {
				t.Error("refused", v)
			}
		}
		for _, v := range c.bad {
			if httpapi.DecodeJSON([]byte(v), c.into()) == nil {
				t.Errorf("%T accepted %s", c.into(), v)
			}
		}
	}
}
