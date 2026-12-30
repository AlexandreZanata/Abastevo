package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestGoodsWireContract(t *testing.T) {
	const body = `{"draft_id":"7b0e2a54-0000-4000-8000-000000000021","sale_id":"7b0e2a54-0000-4000-8000-000000000022","legal_entity_id":"7b0e2a54-0000-4000-8000-000000000023","entity_revision":1,"establishment_id":"7b0e2a54-0000-4000-8000-000000000024","establishment_revision":1,"product_revision":1,"sku":"MESA-01","model":"55","scenario":"SIMPLES_RESALE_CASH_2026","issued_at":"2026-12-22T11:00:00-04:00","series":1,"number":7,"numeric_code":"48261537","issuer_ie":"000000001","issuer_postal_code":"78890000","issuer_street":"Rua sintética","issuer_number":"1","issuer_district":"Centro","buyer_cnpj":"ZZBUYER0000140","buyer_postal_code":"78890000","buyer_street":"Rua do comprador","buyer_number":"2","buyer_district":"Centro"}`
	var input goodsPreview
	if httpapi.DecodeJSON([]byte(body), &input) != nil || !app.GoodsPreviewRequest(input).ValidReferences() {
		t.Fatal("valid input rejected")
	}
	for _, v := range []any{input, app.GoodsPreviewRequest(input), input.GoodsPreviewInput, app.GoodsPreview{XML: "ZZBUYER"}} {
		if strings.Contains(fmt.Sprintf("%+v %#v %s", v, v, v), "ZZBUYER") {
			t.Fatal("private diagnostic")
		}
	}
	for _, v := range []any{input, app.GoodsPreviewRequest(input), input.GoodsPreviewInput} {
		if b, err := json.Marshal(v); err != nil || string(b) != `"[private goods preview]"` {
			t.Fatal("unredacted input")
		}
	}
	malformed := func(raw string) {
		t.Helper()
		if httpapi.DecodeJSON([]byte(raw), &input) == nil {
			t.Fatal("unexpected input accepted")
		}
	}
	var obj map[string]any
	if json.Unmarshal([]byte(body), &obj) != nil || len(obj) != 24 {
		t.Fatal("fixture")
	}
	for k, v := range obj {
		delete(obj, k)
		data, _ := json.Marshal(obj)
		malformed(string(data))
		obj[k] = nil
		data, _ = json.Marshal(obj)
		malformed(string(data))
		delete(obj, k)
		obj[strings.ToUpper(k)] = v
		data, _ = json.Marshal(obj)
		malformed(string(data))
		delete(obj, strings.ToUpper(k))
		obj[k] = v
	}
	// The commercial request can name reviewed products but cannot send
	// their amounts, payment data or any additional declarations.
	const ref = `{"sale_id":"7b0e2a54-0000-4000-8000-000000000022","sku":"MESA-01","product_revision":1}`
	doc := func(items string) string { return `{"document_items":` + items + "," + body[1:] }
	if httpapi.DecodeJSON([]byte(doc("["+ref+"]")), &input) != nil || !app.GoodsPreviewRequest(input).ValidReferences() || len(input.DocumentItems) != 1 {
		t.Fatal("commercial reference rejected")
	}
	for _, value := range []string{"null", "[]", "[null]", `[{"sale_id":null}]`,
		"[" + strings.Replace(ref, "sku", "SKU", 1) + "]",
		"[" + strings.Replace(ref, `"sku":"MESA-01"`, `"sku":null`, 1) + "]",
		`[{"price":123,` + ref[1:] + "]",
		`[{"sku":"MESA-01",` + ref[1:] + "]"} {
		malformed(doc(value))
	}
	for _, bad := range []string{`"issuer_cnpj":"x"`, `"amount_centavos":1`, `"environment":2`, `"sku":"MESA-01"`, `"xml":""`, `"price":0`} {
		malformed("{" + bad + "," + body[1:])
	}
	for _, bad := range []string{`"include_qr_preview":null`, `"INCLUDE_QR_PREVIEW":true`,
		`"include_qr_preview":true,"include_qr_preview":false`, `"include_qr_preview":true,"Include_QR_Preview":false`,
		`"include_qr_preview":1`, `"include_qr_preview":"true"`, `"qrCode":"test"`, `"urlChave":"test"`} {
		malformed("{" + bad + "," + body[1:])
	}
	for _, tc := range []struct {
		model, flag string
		valid       bool
	}{
		{"55", "false", true}, {"55", "true", false}, {"65", "true", true}, {"65", "false", true},
	} {
		raw := `{"include_qr_preview":` + tc.flag + "," + strings.Replace(body[1:], `"model":"55"`, `"model":"`+tc.model+`"`, 1)
		if httpapi.DecodeJSON([]byte(raw), &input) != nil || app.GoodsPreviewRequest(input).ValidReferences() != tc.valid {
			t.Fatal("wrong QR wire or model constraint", tc.model, tc.flag)
		}
	}
	for _, bad := range []string{`"consumer_document":null`, `"consumer_document":""`, `"consumer_document":52998224725`,
		`"Consumer_Document":"52998224725"`, `"consumer_document":"52998224725","consumer_document":"52998224725"`} {
		malformed("{" + bad + "," + body[1:])
	}
	for _, tc := range []struct {
		model string
		valid bool
	}{{"65", true}, {"55", false}} {
		raw := `{"include_qr_preview":true,"consumer_document":"52998224725",` + strings.Replace(body[1:], `"model":"55"`, `"model":"`+tc.model+`"`, 1)
		if httpapi.DecodeJSON([]byte(raw), &input) != nil || input.ConsumerDocument != "52998224725" ||
			app.GoodsPreviewRequest(input).ValidReferences() != tc.valid {
			t.Fatal("wrong consumer wire or model constraint", tc.model)
		}
		if strings.Contains(fmt.Sprintf("%+v %#v", input, app.GoodsPreviewRequest(input)), "52998224725") {
			t.Fatal("personal document disclosed")
		}
	}
	// JSON decoding discards outer whitespace before custom unmarshalling.
	// The integration test exercises the full HTTP bound including padding.
	malformed("{" + strings.Repeat(" ", 8193) + body[1:])
	if input.UnmarshalJSON([]byte(strings.Repeat(" ", 8193)+body)) == nil {
		t.Fatal("oversized input")
	}
	malformed(strings.Replace(body, "Centro", "\xff", 1))
	malformed(strings.Replace(body, `"number":7`, `"number":7.0`, 1))
}
