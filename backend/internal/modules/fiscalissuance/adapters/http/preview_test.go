package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestPreviewExactFields(t *testing.T) {
	const body = `{"draft_id":"7b0e2a54-0000-4000-8000-000000002201","sale_id":"7b0e2a54-0000-4000-8000-000000002202","legal_entity_id":"7b0e2a54-0000-4000-8000-000000002203","entity_revision":1,"establishment_id":"7b0e2a54-0000-4000-8000-000000002204","establishment_revision":3,"competence":"2026-11-01","regime":"SIMPLES_ME_EPP","provider_city":"5107925","service_city":"5107925","issue_city":"5107925","service_code":"140101","profile":"DOMESTIC_B2B_SIMPLIFIED","issued_at":"2026-11-02T08:00:00-04:00","series":1,"number":7,"provider_im":"","municipal_code":"","description":"Synthetic","simples_basis_points":0,"buyer_cnpj":"ZZBUYER0000140","buyer_name":"Teste","buyer_city":"5107925","buyer_postal_code":"78000001","buyer_street":"Teste","buyer_number":"S/N","buyer_district":"Teste","nbs":"","operation":"","cst":"","classification":""}`
	var in draftPreview
	if httpapi.DecodeJSON([]byte(body), &in) != nil || in.EntityRevision != 1 || in.SimplesBasisPoints == nil || *in.SimplesBasisPoints != 0 || strings.Contains(fmt.Sprintf("%#v", in), "ZZBUYER") {
		t.Fatal("required inputs and redaction")
	}
	if raw, err := json.Marshal(in); err != nil || strings.Contains(string(raw), "ZZBUYER") {
		t.Fatal("unredacted preview input")
	}
	reject := func(raw string) {
		t.Helper()
		if httpapi.DecodeJSON([]byte(raw), new(draftPreview)) == nil {
			t.Fatal("accepted malformed preview")
		}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for _, k := range keys {
		v := m[k]
		delete(m, k)
		b, _ := json.Marshal(m)
		reject(string(b))
		m[k] = nil
		b, _ = json.Marshal(m)
		reject(string(b))
		m[k] = v
	}
	for _, key := range []string{"provider_cnpj", "amount_centavos", "xml", "endpoint", "operation_id", "sign", "password", "number", `\u0062uyer_name`} {
		reject(body[:len(body)-1] + `,"` + key + `":1}`)
	}
	reject(strings.Replace(body, "buyer_name", "Buyer_Name", 1))
	reject(strings.Replace(body, "Synthetic", strings.Repeat("A", client.MaxBody), 1))
	reject(strings.Replace(body, `"number":7`, `"number":"7"`, 1))
	reject(body + body)

	// B-BR-FIS-264. The variant is one complete object or it is absent.
	with := func(value string) string { return body[:len(body)-1] + `,"variant":` + value + `}` }
	const variant = `{"buyer_cpf":"52998224725","iss_withheld_basis_points":0,"unconditional_discount_centavos":345}`
	var wide draftPreview
	if httpapi.DecodeJSON([]byte(with(variant)), &wide) != nil || wide.Variant == nil || wide.Variant.BuyerCPF != "52998224725" || wide.Variant.DiscountCentavos != 345 || in.Variant != nil {
		t.Fatal("complete variant")
	}
	if raw, err := json.Marshal(wide.Variant); err != nil || strings.Contains(string(raw)+fmt.Sprintf("%#v %+v", wide, *wide.Variant), "52998") {
		t.Fatal("unredacted variant")
	}
	for _, bad := range []string{`null`, `{}`, `[]`, `""`, `{"buyer_cpf":"52998224725"}`,
		strings.Replace(variant, `"52998224725"`, "null", 1), strings.Replace(variant, `"52998224725"`, "52998224725", 1),
		strings.Replace(variant, "buyer_cpf", "Buyer_CPF", 1), strings.Replace(variant, ":345", ":3.45", 1),
		strings.Replace(variant, ":345", `:345,"iss_withheld_basis_points":200`, 1), strings.Replace(variant, ":345", `:345,"profile":"X"`, 1)} {
		reject(with(bad))
	}
	reject(strings.Replace(with(variant), `"variant"`, `"Variant"`, 1))
	reject(with(variant)[:len(with(variant))-1] + `,"variant":` + variant + `}`)
}
