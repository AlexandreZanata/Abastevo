package apicontract

import (
	"maps"
	"testing"
)

func TestFiscalCommercialPreviewContract(t *testing.T) {
	type obj = map[string]any
	op := fiscalPrivatePreview(t, "drafts/goods-preview")
	request := op.RequestBody.Value.Content.Get("application/json")
	response := op.Responses.Status(200).Value.Content.Get("application/json")
	ref := obj{"sale_id": "7b0e2a54-0000-4000-8000-000000000022", "sku": "MESA-01", "product_revision": 1.0}
	bad := maps.Clone(ref)
	bad["amount_centavos"] = 100.0
	large := make([]any, 21)
	for i := range large {
		large[i] = ref
	}
	checkPreviewSchema(t, request, map[string][]any{"document_items": {[]any{ref}, large[:20]}}, map[string][]any{
		"document_items": {nil, []any{}, large, []any{nil}, []any{bad}, []any{obj{"sku": "MESA-01"}}},
		"payments":       {[]any{}},
	})
	item := maps.Clone(ref)
	maps.Copy(item, obj{"unit": "UN", "quantity_milli": 1000.0, "amount_centavos": 100.0, "discount_centavos": 0.0, "freight_centavos": 0.0})
	payment := obj{"method": "PIX", "amount_centavos": 100.0}
	document := obj{"external_number": "7", "model": "55", "items": []any{item}, "payments": []any{payment}, "discount_centavos": 0.0, "freight_centavos": 0.0, "total_centavos": 100.0}
	invalid := maps.Clone(document)
	invalid["payments"] = []any{obj{"method": "PIX", "amount_centavos": 100.0, "reference": "not-accepted"}}
	checkPreviewSchema(t, response, map[string][]any{"document": {document}}, map[string][]any{"document": {nil, invalid}})
	draft := obj{"draft_id": "7b0e2a54-0000-4000-8000-000000000021", "sale_id": ref["sale_id"], "model": "55", "amount_centavos": 100.0, "quantity_milli": 1000.0, "document": document}
	schema := loadSpec(t).Components.Schemas["EnterpriseFiscalGoodsDraft"].Value
	if err := schema.VisitJSON(draft); err != nil {
		t.Fatal("missing merchandise document", err)
	}
	for field, value := range (obj{"model": "NFSE", "external_number": "00", "payments": []any{payment, payment, payment, payment, payment}, "items": []any{}, "total_centavos": 0.0, "buyer": "unexpected"}) {
		altered := maps.Clone(document)
		altered[field] = value
		draft["document"] = altered
		if schema.VisitJSON(draft) == nil {
			t.Error(field)
		}
	}
}
