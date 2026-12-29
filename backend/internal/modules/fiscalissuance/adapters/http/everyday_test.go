package http

import (
	"encoding/json"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

const everydayID = "7b0e2a54-0000-4000-8000-000000001301"

// B-BR-FIS-130. The command keeps an explicit zero and refuses anything else.
func TestCorrectionCommand(t *testing.T) {
	const canon = `{"kind":"CORRECTION","expected_revision":2,"corrects_id":"` + everydayID + `","quantity_delta_milli":0,"value_delta_centavos":-9000}`
	const head = `{"schema_version":1,"operation_id":"` + everydayID + `",`
	var p posting
	if err := httpapi.DecodeJSON([]byte(head+canon[1:]), &p); err != nil || !p.Input.Valid() || !machinePostingFields([]byte(head+canon[1:])) {
		t.Fatal("correction refused", err)
	}
	if raw, err := json.Marshal(p.Input); err != nil || string(raw) != canon {
		t.Fatalf("receipt binding %s", raw)
	}
	for _, bad := range []string{
		`"kind":"CORRECTION","expected_revision":2,"corrects_id":"` + everydayID + `","value_delta_centavos":-9000}`,
		`"kind":"CORRECTION","expected_revision":2,"corrects_id":"` + everydayID + `","quantity_delta_milli":0}`,
		`"kind":"CORRECTION","corrects_id":"` + everydayID + `","quantity_delta_milli":0,"value_delta_centavos":1}`,
		`"kind":"CORRECTION","expected_revision":2,"quantity_delta_milli":0,"value_delta_centavos":1}`,
		canon[1:len(canon)-1] + `,"sku":"X"}`, canon[1:len(canon)-1] + `,"Corrects_ID":"` + everydayID + `"}`,
		canon[1:len(canon)-1] + `,"value_delta_centavos":1}`, canon[1:len(canon)-1] + `,"original_id":"` + everydayID + `"}`,
		`"kind":"SERVICE","amount_centavos":1,"corrects_id":"` + everydayID + `"}`,
		`"kind":"SERVICE","amount_centavos":1,"quantity_delta_milli":0}`,
	} {
		var in posting
		if httpapi.DecodeJSON([]byte(head+bad), &in) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// B-BR-FIS-133. An omitted link keeps the first contract and its receipt.
func TestDraftReplacementCommand(t *testing.T) {
	const head = `{"schema_version":1,"operation_id":"` + everydayID + `","sale_id":"` + everydayID + `","model":"65"`
	var in draft
	if err := httpapi.DecodeJSON([]byte(head+"}"), &in); err != nil || !in.Prepare.Valid() {
		t.Fatal(err)
	}
	if raw, err := json.Marshal(in.Prepare); err != nil || string(raw) != `{"sale_id":"`+everydayID+`","model":"65"}` {
		t.Fatalf("changed prior receipt %s", raw)
	}
	if err := httpapi.DecodeJSON([]byte(head+`,"replaces_id":"`+everydayID+`"}`), &in); err != nil || !in.Prepare.Valid() || in.ReplacesID != everydayID {
		t.Fatal("replacement refused", err)
	}
	in.Model = "NFSE"
	if in.Prepare.Valid() {
		t.Fatal("a service draft has no second model")
	}
	for _, tail := range []string{`"replaces_id":null`, `"replaces_id":""`, `"Replaces_id":"` + everydayID + `"`, `"replaces":"x"`} {
		if httpapi.DecodeJSON([]byte(head+","+tail+"}"), &draft{}) == nil {
			t.Errorf("accepted %s", tail)
		}
	}
}
