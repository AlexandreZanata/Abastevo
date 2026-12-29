package application

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

func goodsRequest(model string, amount int64) (GoodsPreviewRequest, Provider, Product) {
	id := func(n string) string { return "7b0e2a54-0000-4000-8000-0000000000" + n }
	in := GoodsPreviewInput{DraftID: id("21"), SaleID: id("22"), EntityID: id("23"), EntityRevision: 1,
		EstablishmentID: id("24"), EstablishmentRevision: 1, ProductRevision: 1, SKU: "MESA-01", Model: model,
		Scenario: goods.Scenario, IssuedAt: "2026-12-22T11:00:00-04:00", Series: 1, Number: 7, NumericCode: "48261537",
		IssuerIE: "000000001", IssuerPostalCode: "78890000", IssuerStreet: "Rua A", IssuerNumber: "1", IssuerDistrict: "Centro"}
	if model == "55" {
		in.BuyerCNPJ, in.BuyerPostalCode, in.BuyerStreet, in.BuyerNumber, in.BuyerDistrict = "ZZBUYER0000140", "78890000", "Rua B", "2", "Centro"
	}
	p := Provider{EntityID: in.EntityID, EntityRevision: 1, EstablishmentID: in.EstablishmentID, EstablishmentRevision: 1,
		CNPJ: "ZZTEST00000101", Name: "Emissor de teste", City: "5107925"}
	v := Product{SKU: in.SKU, Unit: "UN", Revision: 1, Status: "DECLARED", Issuance: "BLOCKED",
		Profile:      &product.Profile{Description: "Mesa", Origin: "0", GTIN: "SEM GTIN", NCM: "94033000"},
		NCMReference: &product.NCMReference{Edition: "2026-12-10", Listed: true},
		Draft:        &GoodsDraft{DraftID: in.DraftID, SaleID: in.SaleID, Model: model, Quantity: 1000, Amount: amount}}
	return GoodsPreviewRequest{GoodsPreviewInput: in}, p, v
}

func TestGoodsScenarioPeriodRefusal(t *testing.T) {
	at := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		issued, scenario string
		want             error
	}{
		{"2026-12-31T23:59:59-04:00", goods.Scenario, nil},
		{"2027-01-01T00:00:00-04:00", goods.ScenarioPreRTC, nil},
		{"2027-02-28T23:59:59-04:00", goods.ScenarioPreRTC, nil},
		{"2027-03-01T00:00:00-04:00", goods.ScenarioPreRTC, ErrScenarioPeriod},
		{"2025-12-31T23:59:59-04:00", goods.Scenario, ErrScenarioPeriod},
		{"2027-01-01T00:00:00-04:00", goods.Scenario, ErrInvalid},
		{"2026-12-31T23:59:59-04:00", goods.ScenarioPreRTC, ErrInvalid},
		// The local clock decides. Another offset is never converted.
		{"2027-03-01T03:59:59Z", goods.ScenarioPreRTC, ErrInvalid},
	} {
		in, p, v := goodsRequest("55", 1000)
		in.IssuedAt, in.Scenario = tc.issued, tc.scenario
		_, err := in.Snapshot(p, v, at)
		_, sealed := in.GoodsPreviewInput.Snapshot(p, v, at)
		if !errors.Is(err, tc.want) || err != sealed || tc.want != nil && !errors.Is(err, ErrInvalid) ||
			errors.Is(err, ErrScenarioPeriod) != (tc.want == ErrScenarioPeriod) {
			t.Fatal(tc.issued, tc.scenario, err)
		}
	}
	// The period answers before the clock, so the reason stays specific today.
	in, p, v := goodsRequest("55", 1000)
	in.IssuedAt = "2027-03-01T00:00:00-04:00"
	if _, err := in.Snapshot(p, v, time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)); err != ErrScenarioPeriod {
		t.Fatal("future date outside every period", err)
	}
	in.IssuedAt, in.Scenario = "2027-01-01T00:00:00-04:00", goods.ScenarioPreRTC
	if _, err := in.Snapshot(p, v, time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)); err != ErrInvalid {
		t.Fatal("future date accepted", err)
	}
}

func TestGoodsConsumerDocument(t *testing.T) {
	at := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		model, document string
		amount          int64
		want            error
	}{
		{"65", "", 99_999, nil},
		{"65", "", 100_000, ErrConsumerRequired},
		{"65", "52998224725", 100_000, nil},
		{"65", "ZZBUYER0000140", 100_000, nil},
		{"65", "52998224724", 100_000, ErrConsumerDocument},
		{"65", "ZZTEST00000101", 100_000, ErrConsumerDocument},
		{"65", "529982247", 1000, ErrConsumerDocument},
		{"65", "529.982.247-25", 1000, ErrConsumerDocument},
		{"65", "52998224725", 1_000_000, ErrInvalid},
		{"55", "52998224725", 1000, ErrInvalid},
	} {
		in, p, v := goodsRequest(tc.model, tc.amount)
		in.ConsumerDocument = tc.document
		s, err := in.Snapshot(p, v, at)
		if !errors.Is(err, tc.want) || tc.want == ErrInvalid && err != ErrInvalid || tc.want != nil && !errors.Is(err, ErrInvalid) {
			t.Fatal(tc.model, tc.document, tc.amount, err)
		}
		if err == nil && s.BuyerCPF+s.BuyerCNPJ != tc.document {
			t.Fatal("consumer lost between the request and the snapshot")
		}
	}
	// The sealed 55 declarations have no consumer field and ignore the wrapper.
	in, p, v := goodsRequest("55", 1000)
	in.ConsumerDocument = "52998224725"
	if s, err := in.GoodsPreviewInput.Snapshot(p, v, at); err != nil || s.BuyerCPF != "" {
		t.Fatal("wrapper field reached the sealed declarations")
	}
}
