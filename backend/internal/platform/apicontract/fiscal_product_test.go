package apicontract

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/ncm"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	grants "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/getkin/kin-openapi/openapi3"
)

// B-BR-FIS-029. Read by exactly one source. Only the profile is editable.
// Stock quantity, unit, linked sale and blocked issuance are server facts.
func TestFiscalProductContract(t *testing.T) {
	for _, action := range []string{"products/read", "products/save"} {
		if grants.RequiredScope(action) != "" {
			t.Fatal("private product action has a machine scope")
		}
	}
	doc := loadSpec(t)
	type obj = map[string]any
	check := func(name string, valid bool, body obj) {
		t.Helper()
		schema := doc.Components.Schemas["EnterpriseFiscal"+name]
		if schema == nil || schema.Value == nil {
			t.Fatal("missing product schema", name)
		}
		if (schema.Value.VisitJSON(body) == nil) != valid {
			t.Fatalf("%s expected valid=%v for %.240v", name, valid, body)
		}
	}
	closed := func(name string, valid obj, rejected map[string][]any) {
		t.Helper()
		check(name, true, valid)
		for key := range valid {
			incomplete := maps.Clone(valid)
			delete(incomplete, key)
			check(name, false, incomplete)
			incomplete[key] = nil
			check(name, false, incomplete)
		}
		for field, values := range rejected {
			for _, v := range values {
				bad := maps.Clone(valid)
				bad[field] = v
				check(name, false, bad)
			}
		}
	}
	const draftID = "7b0e2a54-0000-4000-8000-000000005204"
	const saleID = "7b0e2a54-0000-4000-8000-000000005202"
	const tooLarge = float64(product.MaxRevision + 1)
	// BUC-FIS-NCM-02. Only a read of an existing declaration carries
	// the dated list check. A miss never erases a declaration.
	reference := obj{"edition": "2026-12-10", "listed": true}
	closed("NCMReference", reference, map[string][]any{
		"edition": {"2026-12-09", "2026-12-10T00:00:00Z", float64(20261210)},
		"listed":  {"true", float64(1)}, "ncm": {"84212300"}, "rate": {float64(0)},
	})
	closed("ProductRead", obj{"sku": "FILTER"}, map[string][]any{
		"sku": {"", "filter", "-BAD", strings.Repeat("A", 41)}, "draft_id": {draftID}, "org_id": {saleID}, "ncm_reference": {reference},
	})
	closed("ProductRead", obj{"draft_id": draftID}, map[string][]any{
		"draft_id": {"", "00000000-0000-0000-0000-000000000000"}, "sale_id": {saleID}, "ncm_reference": {reference},
	})

	profile := obj{"description": "Filtro sintético", "ncm": "84212300", "origin": "0", "gtin": "SEM GTIN", "cest": ""}
	closed("ProductProfile", profile, map[string][]any{
		"description": {"", " Test", "Test ", "a\nb", "a\u00adb", "東京", strings.Repeat("a", 121)},
		"ncm":         {"00000000", "1234567", "1234567x", float64(12345678)}, "origin": {"9", "00", float64(0)},
		"gtin": {"", "sem gtin", "00000000", "000000000000", "0000000000000", "00000000000000", "123456789", "1234567A", float64(12345678)},
		"cest": {"0000000", "123456", "12345678", float64(1234567)}, "tax_rate": {float64(1)}, "ncm_reference": {reference}, "listed": {true},
	})
	for _, gtin := range []string{"00000017", "000000000017", "0000000000017", "00000000000017"} {
		check("ProductProfile", true, obj{"description": strings.Repeat("Ç", 120), "ncm": "84212300", "origin": "8", "gtin": gtin, "cest": "0000001"})
	}
	save := obj{"schema_version": float64(1), "operation_id": "7b0e2a54-0000-4000-8000-000000005219", "sku": "FILTER", "expected_revision": float64(0), "profile": profile}
	closed("ProductSave", save, map[string][]any{
		"schema_version": {float64(2)}, "operation_id": {"bad"}, "sku": {"filter"}, "profile": {obj{}}, "ncm_reference": {reference}, "edition": {"2026-12-10"},
		"expected_revision": {float64(-1), 1.5, tooLarge, "0"}, "revision": {float64(1)}, "unit": {"UN"}, "draft_id": {draftID},
	})
	save["expected_revision"] = float64(1)
	check("ProductSave", true, save)

	draft := obj{"draft_id": draftID, "sale_id": saleID, "model": "55", "quantity_milli": float64(1), "amount_centavos": float64(1)}
	closed("GoodsDraft", draft, map[string][]any{
		"model": {"NFSE", float64(55)}, "quantity_milli": {float64(0), float64(ledger.MaxQuantityMilli + 1)},
		"amount_centavos": {float64(0), float64(ledger.MaxValueCentavos + 1), "1"}, "revenue_centavos": {float64(1)}, "ncm_reference": {reference},
	})
	draft["model"], draft["quantity_milli"], draft["amount_centavos"] = "65", float64(ledger.MaxQuantityMilli), float64(ledger.MaxValueCentavos)
	check("GoodsDraft", true, draft)
	product := obj{"sku": "FILTER", "unit": "UN", "status": "MISSING", "revision": float64(0), "issuance": "BLOCKED"}
	closed("Product", product, map[string][]any{
		"unit": {"LT"}, "status": {"DECLARED"}, "revision": {float64(1)}, "profile": {profile, nil}, "ncm_reference": {reference, nil}, "draft": {nil, obj{}}, "issuance": {"AUTHORIZED"},
	})
	product["draft"] = draft
	check("Product", true, product)
	delete(product, "draft")
	product["profile"], product["revision"], product["status"] = profile, tooLarge-1, "DECLARED"
	product["ncm_reference"] = reference
	closed("Product", product, map[string][]any{
		"status": {"MISSING", "VERIFIED"}, "revision": {float64(0), tooLarge}, "profile": {obj{}}, "issuance": {"AUTHORIZED"},
		"ncm_reference": {obj{}, false, obj{"edition": "2026-12-10", "listed": true, "other": true}},
	})
	product["draft"] = draft
	check("Product", true, product)
	product["ncm_reference"] = obj{"edition": "2026-12-10", "listed": false}
	unlisted := maps.Clone(profile)
	unlisted["ncm"] = "99999999"
	product["profile"] = unlisted
	check("Product", true, product)
	delete(product, "draft")
	check("Product", true, product)
}

// The GS1 check digit and links between request and response need server
// validation in addition to the shape and digit rules in OpenAPI.
func TestFiscalProductExamplesMatchServer(t *testing.T) {
	doc := loadSpec(t)
	decode := func(media *openapi3.MediaType, dst any) {
		t.Helper()
		raw, err := json.Marshal(media.Example)
		if err != nil || httpapi.DecodeJSON(raw, dst) != nil {
			t.Fatal("product example incompatible with server DTO")
		}
		rendered, err := json.Marshal(dst)
		var body map[string]any
		if err != nil || json.Unmarshal(rendered, &body) != nil || media.Schema.Value.VisitJSON(body) != nil {
			t.Fatal("product DTO drift")
		}
	}
	const prefix = "/v1/orgs/{org_id}/fiscal/products/"
	read, save := doc.Paths.Value(prefix+"read"), doc.Paths.Value(prefix+"save")
	if read == nil || read.Post == nil || save == nil || save.Post == nil {
		t.Fatal("private merchandise routes missing")
	}
	var query fiscal.ProductLookup
	var result fiscal.Product
	var cmd struct {
		fiscal.ProductInput
		OperationID string `json:"operation_id"`
		Version     int    `json:"schema_version"`
	}
	decode(read.Post.RequestBody.Value.Content.Get("application/json"), &query)
	decode(read.Post.Responses.Value("200").Value.Content.Get("application/json"), &result)
	decode(save.Post.RequestBody.Value.Content.Get("application/json"), &cmd)
	if !cmd.Valid() || !query.Valid() || result.Draft == nil || result.Draft.DraftID != query.DraftID ||
		result.Profile == nil || *result.Profile != cmd.Profile || result.Revision != cmd.ExpectedRevision+1 ||
		result.SKU != cmd.SKU || result.Issuance != "BLOCKED" || result.Status != "DECLARED" {
		t.Fatal("product declaration disagrees with the linked goods example")
	}
	match, ok := ncm.Lookup(result.Profile.NCM)
	if !ok || result.Profile.NCM != "84212300" || !match.Listed || result.NCMReference == nil || *result.NCMReference != match {
		t.Fatal("NCM example disagrees with the pinned edition")
	}
	checkResponse := func() {
		t.Helper()
		raw, err := json.Marshal(result)
		var body map[string]any
		if err != nil || json.Unmarshal(raw, &body) != nil || doc.Components.Schemas["EnterpriseFiscalProduct"].Value.VisitJSON(body) != nil {
			t.Fatal("product reference drift on server response")
		}
	}
	// An unlisted declaration still carries listed=false. An undeclared
	// product must omit the reference entirely, even with a draft.
	result.Profile.NCM = "99999999"
	miss, ok := ncm.Lookup(result.Profile.NCM)
	if !ok || miss.Listed {
		t.Fatal("negative NCM example changed")
	}
	result.NCMReference = &miss
	checkResponse()
	result.Profile, result.NCMReference, result.Status, result.Revision = nil, nil, "MISSING", 0
	checkResponse()
}
