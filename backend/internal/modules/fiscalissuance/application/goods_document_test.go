package application

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

func commercialPreview(model string) (GoodsPreviewRequest, Provider, Product) {
	in, issuer, v := goodsRequest(model, 99)
	in.IncludeQRPreview = model == "65"
	var items []GoodsDocumentItem
	product := v
	product.Draft = nil
	for _, line := range []struct {
		sale                     string
		gross, discount, freight int64
	}{
		{in.SaleID, 100, 3, 2}, {"7b0e2a54-0000-4000-8000-000000000025", 200, 7, 3},
	} {
		if model == "65" {
			line.freight = 0
		}
		ref := GoodsDocumentReference{SaleID: line.sale, SKU: v.SKU, ProductRevision: v.Revision}
		in.DocumentItems = append(in.DocumentItems, ref)
		items = append(items, GoodsDocumentItem{SaleID: line.sale, SKU: v.SKU, Unit: v.Unit, ProductRevision: v.Revision, Quantity: 1000,
			Amount: line.gross, Discount: line.discount, Freight: line.freight, Product: product})
	}
	freight := int64(5)
	if model == "65" {
		freight = 0
		v.Draft.Amount = 97
	}
	v.Draft.Document = &GoodsDocument{ExternalNumber: "7", Model: model, Items: items, Discount: 10, Freight: freight, Total: 290 + freight,
		Payments: []GoodsDocumentPayment{{Method: goods.Pix, Amount: 200}, {Method: goods.Credit, Amount: 90 + freight}}}
	return in, issuer, v
}

func TestCommercialPreviewReferences(t *testing.T) {
	at := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	in, issuer, v := commercialPreview("55")
	d, err := in.DocumentSnapshot(issuer, v, at)
	if err != nil || d.Layout != goods.ItemsSimplesV1 || len(d.Items) != 2 || d.Items[0].AmountCentavos != 100 || d.Items[1].AmountCentavos != 200 || d.Payments[1].Method != goods.Credit {
		t.Fatal("full document", err)
	}
	if _, err := in.Snapshot(issuer, v, at); err == nil {
		t.Fatal("commercial draft reached one-item serializer")
	}
	if _, err := in.GoodsPreviewInput.Snapshot(issuer, v, at); err == nil {
		t.Fatal("commercial draft reached numbering journal")
	}
	for name, change := range map[string]func(*GoodsPreviewRequest, *GoodsDocument){
		"legacy": func(in *GoodsPreviewRequest, _ *GoodsDocument) { in.DocumentItems = nil },
		"swapped": func(in *GoodsPreviewRequest, _ *GoodsDocument) {
			in.DocumentItems[0], in.DocumentItems[1] = in.DocumentItems[1], in.DocumentItems[0]
		},
		"stale second product": func(in *GoodsPreviewRequest, _ *GoodsDocument) { in.DocumentItems[1].ProductRevision++ },
		"SKU":                  func(in *GoodsPreviewRequest, _ *GoodsDocument) { in.DocumentItems[1].SKU = "DIFFERENT" },
		"missing profile":      func(_ *GoodsPreviewRequest, d *GoodsDocument) { d.Items[1].Product.Profile = nil },
		"discount":             func(_ *GoodsPreviewRequest, d *GoodsDocument) { d.Items[1].Discount++ },
		"freight":              func(_ *GoodsPreviewRequest, d *GoodsDocument) { d.Items[1].Freight-- },
		"payment":              func(_ *GoodsPreviewRequest, d *GoodsDocument) { d.Payments[1].Amount-- },
		"total":                func(_ *GoodsPreviewRequest, d *GoodsDocument) { d.Total-- },
	} {
		in, issuer, v := commercialPreview("55")
		change(&in, v.Draft.Document)
		if _, err := in.DocumentSnapshot(issuer, v, at); err == nil {
			t.Error(name)
		}
	}
}

// Model 65 uses the final amount, even when each line is below the limit.
func TestCommercialPreviewConsumer(t *testing.T) {
	at := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	in, issuer, v := commercialPreview("65")
	d := v.Draft.Document
	d.Items[0].Amount, d.Items[1].Amount = 50005, 50005
	d.Items[0].Discount, d.Items[1].Discount = 5, 5
	d.Total, v.Draft.Amount, d.Payments[1].Amount = 100000, 50000, 99800
	if _, err := in.DocumentSnapshot(issuer, v, at); err != ErrConsumerRequired {
		t.Fatal("anonymous total", err)
	}
	in.ConsumerDocument = "ZZBUYER0000140"
	if _, err := in.DocumentSnapshot(issuer, v, at); err != nil {
		t.Fatal("identified", err)
	}
	d.Total, d.Items[1].Amount, d.Payments[1].Amount = 1000000, 950005, 999800
	d.Items[0].Discount, d.Items[1].Discount = 1, 9
	v.Draft.Amount = 50004
	if _, err := in.DocumentSnapshot(issuer, v, at); err == nil {
		t.Fatal("unaddressed model 65")
	}
}
