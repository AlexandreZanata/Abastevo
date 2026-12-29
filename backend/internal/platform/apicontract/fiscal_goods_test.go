package apicontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/ncm"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

// B-BR-FIS-031. The company supplies only the details of a synthetic
// scenario. Seller identity, quantities and prices remain server-owned.
func TestFiscalGoodsPreviewContract(t *testing.T) {
	op := fiscalPrivatePreview(t, "drafts/goods-preview")
	request := op.RequestBody.Value.Content.Get("application/json")
	sample := checkPreviewSchema(t, request, map[string][]any{
		"series":           {float64(889)},
		"number":           {float64(999999999)},
		"product_revision": {float64(9007199254740991)},
		"issuer_street":    {"Áá", strings.Repeat("á", 60)},
		"numeric_code":     {"00000008"},
		"issued_at":        {"2026-01-01T00:00:00-04:00", "2026-12-31T23:59:59-04:00"},
	}, map[string][]any{
		"entity_revision":        {float64(0)},
		"establishment_revision": {float64(-1)},
		"product_revision":       {float64(9007199254740992), "1", float64(0)},
		"sku":                    {"", "x"},
		"model":                  {"NFSE", float64(55), "65"},
		"scenario":               {"", "SIMPLES_RESALE_CASH_2027"},
		"issued_at": {
			"2026-01-01T00:00:00Z", "2026-12-01T10:00:00-03:00", "2026-02-29T12:00:00-04:00",
			"2026-04-31T12:00:00-04:00", "2026-11-01T11:00:00.000-04:00", "2027-01-01T00:00:00-04:00",
		},
		"series":             {float64(0), float64(890), "1"},
		"number":             {float64(0), float64(1000000000)},
		"numeric_code":       {"1234567", "1234567A", "12345678", "01234567", "90123456", "99999999", "00000000"},
		"issuer_ie":          {"000000000", "00000000", "12345678A"},
		"issuer_postal_code": {"00000000", "1234567"},
		"issuer_street":      {"x", " a", "a ", strings.Repeat("a", 61)},
		"issuer_district":    {"Do\nCentro", "東京"},
		"issuer_number":      {"", " 1"},
		"buyer_cnpj":         {"", "zzbuyer0000140", "00000000000000"},
		"buyer_street":       {"", "A", "東京"},
		"buyer_postal_code":  {"", "00000000"},
		"buyer_number":       {"", "1 "},
		"buyer_district":     {"", "A"},
		"issuer_cnpj":        {"ZZTEST00000101"},
		"issuer_name":        {"Test"},
		"description":        {"Mesa"},
		"amount_centavos":    {float64(1)},
		"quantity_milli":     {float64(1)},
		"unit_price":         {"1.00"},
		"xml":                {"<NFe/>"},
	})
	anonymous := maps.Clone(sample)
	anonymous["model"] = "65"
	buyer := []string{"buyer_cnpj", "buyer_postal_code", "buyer_street", "buyer_number", "buyer_district"}
	for _, field := range buyer {
		anonymous[field] = ""
	}
	if len(sample) != 24 || request.Schema.Value.VisitJSON(anonymous) != nil {
		t.Fatal("expected a full request including all empty anonymous buyer fields")
	}
	for _, field := range buyer {
		bad := maps.Clone(anonymous)
		bad[field] = sample[field]
		if request.Schema.Value.VisitJSON(bad) == nil {
			t.Error("identified consumer in anonymous scenario", field)
		}
	}
	response := op.Responses.Value("200").Value.Content.Get("application/json")
	result := checkPreviewSchema(t, response, map[string][]any{
		"quantity_milli":  {float64(1000000000)},
		"amount_centavos": {float64(1000000000000)},
	}, map[string][]any{
		"layout":           {"1.02"},
		"issuance":         {"AUTHORIZED"},
		"signed":           {true},
		"reserved":         {true},
		"environment":      {float64(1), "2"},
		"xml":              {"", "<other/>"},
		"sha256":           {strings.Repeat("A", 64), strings.Repeat("0", 63)},
		"model":            {"NFSE"},
		"unit":             {"x"},
		"product_revision": {float64(0)},
		"issuer_ie":        {"000000001"},
		"amount_centavos":  {float64(0), float64(1000000000001)},
		"quantity_milli":   {float64(0), float64(1000000001)},
	})
	if len(result) != 19 {
		t.Fatal("wrong response width")
	}
	for _, forbidden := range []string{"<Signature/>", "<infNFeSupl/>"} {
		bad := maps.Clone(result)
		bad["xml"] = strings.Replace(result["xml"].(string), "</infNFe>", forbidden+"</infNFe>", 1)
		if response.Schema.Value.VisitJSON(bad) == nil {
			t.Error("forbidden fiscal element accepted")
		}
	}
	result["model"] = "65"
	if response.Schema.Value.VisitJSON(result) == nil {
		t.Error("NFC-e with NF-e XML accepted")
	}
}

// Match the exact 4.00 envelope against the server serializer, including
// escaping, the local clock, the access key and both unit prices.
func TestFiscalGoodsPreviewExampleMatchesSerializer(t *testing.T) {
	op := fiscalPrivatePreview(t, "drafts/goods-preview")
	var in fiscal.GoodsPreviewInput
	var out fiscal.GoodsPreview
	decodeFiscalPreview(t, op.RequestBody.Value.Content.Get("application/json"), &in)
	decodeFiscalPreview(t, op.Responses.Value("200").Value.Content.Get("application/json"), &out)
	provider := fiscal.Provider{
		EntityID: out.EntityID, EntityRevision: out.EntityRevision,
		EstablishmentID: out.EstablishmentID, EstablishmentRevision: out.EstablishmentRevision,
		CNPJ: "ZZTEST00000101", Name: "Teste & Cia", City: "5107925",
	}
	profile := product.Profile{Description: "Mesa <A> & sintética", NCM: "94033000", Origin: "0", GTIN: "SEM GTIN"}
	ref, ok := ncm.Lookup(profile.NCM)
	if !ok || !ref.Listed || !in.ValidReferences() {
		t.Fatal("invalid merchandise example sources")
	}
	sale := fiscal.Product{
		SKU: out.SKU, Unit: out.Unit, Revision: out.ProductRevision, Status: "DECLARED", Issuance: out.Issuance,
		Profile: &profile, NCMReference: &ref,
		Draft: &fiscal.GoodsDraft{DraftID: out.DraftID, SaleID: out.SaleID, Model: out.Model, Quantity: out.Quantity, Amount: out.Amount},
	}
	now := time.Date(2026, 12, 28, 16, 0, 0, 0, time.UTC)
	snapshot, err := in.Snapshot(provider, sale, now)
	if err != nil {
		t.Fatal("synthetic merchandise and declaration disagree")
	}
	xml, err := nfe.PrepareGoods(snapshot)
	if err != nil || string(xml) != out.XML {
		t.Fatal("preview example differs from unsigned server output")
	}

	// Exercise the anonymous branch with a real NFC-e serializer result
	// immediately below the ceiling, then cross it by one centavo.
	in.Model, sale.Draft.Model, out.Model = "65", "65", "65"
	in.BuyerCNPJ, in.BuyerPostalCode, in.BuyerStreet, in.BuyerNumber, in.BuyerDistrict = "", "", "", "", ""
	sale.Draft.Amount, out.Amount = 999999, 999999
	snapshot, err = in.Snapshot(provider, sale, now)
	if err != nil {
		t.Fatal("eligible anonymous buyer rejected")
	}
	xml, err = nfe.PrepareGoods(snapshot)
	if err != nil {
		t.Fatal("NFC-e serializer failed")
	}
	sum := sha256.Sum256(xml)
	out.XML, out.SHA256 = string(xml), hex.EncodeToString(sum[:])
	raw, err := json.Marshal(out)
	var body map[string]any
	schema := op.Responses.Value("200").Value.Content.Get("application/json").Schema.Value
	if err != nil || json.Unmarshal(raw, &body) != nil || schema.VisitJSON(body) != nil {
		t.Fatal("anonymous NFC-e disagrees with the contract")
	}
	body["amount_centavos"] = float64(1000000)
	if schema.VisitJSON(body) == nil {
		t.Error("anonymous sale at the excluded ceiling")
	}
}
