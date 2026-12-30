//go:build integration

package adapters_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// B-BR-FIS-280. The HTTP preview, ordinary draft reader and numbering
// journal must agree on whether a commercial draft is available.
func TestFiscalCommercialGoodsPreview(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		t.Run(model, func(t *testing.T) { commercialGoodsPreview(t, model) })
	}
}

func commercialGoodsPreview(t *testing.T, model string) {
	t.Helper()
	x := expenseSplitFixture(t)
	in := goodsRequest(t, x, model)
	if model == "65" {
		in["include_qr_preview"] = true
	}
	site := in["establishment_id"].(string)
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	ordinary := maps.Clone(in)
	for _, item := range []struct{ sku, unit string }{{"MESA-01", "M"}, {productSKU, "UN"}} {
		x.fiscalEntry(t, at(site, fiscalBody{"kind": "PURCHASE", "sku": item.sku, "unit": item.unit, "quantity_milli": 3000, "amount_centavos": 100}))
	}
	freight, first, amount := 5, 99, "2.95"
	if model == "65" {
		freight, first, amount = 0, 97, "2.90"
	}
	order := fiscalBody{"model": model, "external_number": "1234", "discount_centavos": 10, "freight_centavos": freight,
		"items": []any{
			fiscalBody{"sku": "MESA-01", "unit": "M", "quantity_milli": 1000, "amount_centavos": 100},
			fiscalBody{"sku": productSKU, "unit": "UN", "quantity_milli": 1000, "amount_centavos": 200},
		},
		"payments": []any{
			fiscalBody{"method": "PIX", "amount_centavos": 200},
			fiscalBody{"method": "CREDIT_CARD", "amount_centavos": 90 + freight},
		},
	}
	sale := x.fiscalEntry(t, at(site, fiscalBody{"kind": "COMMERCIAL", "document": order}))
	view := x.call(t, x.owner, "/fiscal/overview/read", fiscalBody{"establishment_id": site}, 200, "", "")
	draft := ""
	for _, d := range view["drafts"].([]any) {
		row := d.(fiscalBody)
		if row["sale_id"] == sale {
			draft = row["operation_id"].(string)
		}
	}
	if draft == "" {
		t.Fatal("no commercial draft")
	}
	in["draft_id"], in["sale_id"] = draft, sale
	lookup := fiscalBody{"draft_id": draft}
	read := func() fiscalBody {
		t.Helper()
		p := x.valid(t, "EnterpriseFiscalProduct", x.call(t, x.owner, productReadPath, lookup, 200, "", ""))
		v := p["draft"].(fiscalBody)
		wantFields(t, v, fiscalBody{"sale_id": sale, "model": model, "amount_centavos": float64(first), "quantity_milli": 1000.0})
		return v["document"].(fiscalBody)
	}
	if read()["items"].([]any)[1].(fiscalBody)["product_revision"] != 0.0 {
		t.Fatal("missing declaration masked")
	}
	x.call(t, x.finance, productSavePath, productCommand(t, 0, "Synthetic product"), 200, "", "")
	doc := read()
	wantFields(t, doc, fiscalBody{"external_number": "1234", "model": model, "total_centavos": float64(290 + freight)})
	items := doc["items"].([]any)
	if len(items) != 2 {
		t.Fatal("wrong item count")
	}
	refs := make([]fiscalBody, 2)
	for i, item := range items {
		row := item.(fiscalBody)
		wantFields(t, row, fiscalBody{"amount_centavos": float64((i + 1) * 100), "discount_centavos": []float64{3, 7}[i], "product_revision": 1.0})
		refs[i] = fiscalBody{"sale_id": row["sale_id"], "product_revision": row["product_revision"], "sku": row["sku"]}
	}

	// Refuse a silent fallback in both directions.
	x.call(t, x.owner, goodsPath, in, 404, "NOT_FOUND", "")
	ordinary["document_items"] = refs
	x.call(t, x.owner, goodsPath, ordinary, 404, "NOT_FOUND", "")
	in["document_items"] = []fiscalBody{refs[1], refs[0]}
	x.call(t, x.owner, goodsPath, in, 404, "NOT_FOUND", "")
	in["document_items"] = refs
	x.call(t, x.finance, goodsPath, in, 403, "FORBIDDEN", "org.legal_entity.manage")
	result := x.valid(t, "EnterpriseFiscalGoodsPreview", x.call(t, x.owner, goodsPath, in, 200, "", ""))
	wantFields(t, result, fiscalBody{"issuance": "BLOCKED", "signed": false, "reserved": false, "amount_centavos": float64(290 + freight), "quantity_milli": 1000.0})
	raw := result["xml"].(string)
	digest := sha256.Sum256([]byte(raw))
	if !reflect.DeepEqual(doc, result["document"]) || result["sha256"] != hex.EncodeToString(digest[:]) || strings.Contains(raw, "Signature") ||
		strings.Count(raw, "<det ") != 2 || strings.Count(raw, "<detPag>") != 2 || strings.Contains(raw, "<infNFeSupl>") != (model == "65") {
		t.Fatal("mismatched commercial preview")
	}
	for _, part := range []string{"<vNF>" + amount + "</vNF>", "<vDesc>0.03</vDesc>", "<vDesc>0.07</vDesc>", "<tPag>17</tPag>", "<tPag>03</tPag>", "<cAut>SIMULADO-2</cAut>"} {
		if !strings.Contains(raw, part) {
			t.Fatal("missing commercial component", part)
		}
	}

	// Even an approved hash of the commercial XML cannot reserve the
	// first sale in the old one-item journal. No counters are consumed.
	w, _, actor, _ := nfeWorkers(t, x)
	approval := nfeUnsignedApproval(t, x, in, 42)
	if replay, err := approval.reserve(t.Context(), w, actor); replay || !errors.Is(err, app.ErrMissing) {
		t.Fatal("commercial sale reached numbering journal", err)
	}
	nfeJournalCounts(t, x, [5]int{})

	x.call(t, x.finance, productSavePath, productCommand(t, 1, "Second declaration"), 200, "", "")
	x.call(t, x.owner, goodsPath, in, 409, "CONFLICT", "")
	refs[1]["product_revision"] = 2
	x.call(t, x.owner, goodsPath, in, 200, "", "")
	x.fiscalEntry(t, at(site, fiscalBody{"kind": "CUSTOMER_RETURN", "corrects_id": refs[1]["sale_id"], "quantity_milli": 100, "expected_revision": 2}))
	x.call(t, x.owner, productReadPath, lookup, 404, "NOT_FOUND", "")
	x.call(t, x.owner, goodsPath, in, 404, "NOT_FOUND", "")
}
