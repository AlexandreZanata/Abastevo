package goods

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/tax"
)

func document(amounts ...int64) Document {
	s := known()
	head := s
	head.SKU, head.Unit, head.QuantityMilli, head.AmountCentavos, head.Profile = "", "", 0, 0, product.Profile{}
	d := Document{Layout: ItemsSimplesV1, Head: head}
	total := int64(0)
	for i, amount := range amounts {
		d.Items = append(d.Items, Item{SKU: fmt.Sprintf("ITEM-%d", i), Unit: "UN", QuantityMilli: 1000, AmountCentavos: amount, Profile: s.Profile})
		total += amount
	}
	d.Payments = []Payment{{Method: Pix, AmountCentavos: total}}
	return d
}

// B-BR-FIS-261. Every centavo of the discount and freight reaches one item.
func TestDocumentAllocation(t *testing.T) {
	d := document(1, 1, 1)
	d.DiscountCentavos, d.FreightCentavos = 2, 1
	d.Payments[0].AmountCentavos = 2
	shares, totals, ok := d.Allocate()
	if !ok || !d.Valid() || totals != (Totals{3, 2, 1, 2}) || shares[0] != (Shares{1, 1}) || shares[1] != (Shares{1, 0}) || shares[2] != (Shares{}) {
		t.Fatal("largest remainder", shares, totals)
	}
	random := rand.New(rand.NewPCG(1, 260))
	for range 2000 {
		amounts := make([]int64, 1+random.IntN(MaxItems))
		sum := int64(0)
		for i := range amounts {
			amounts[i] = 1 + random.Int64N([]int64{3, 1000, 10_000_000}[random.IntN(3)])
			sum += amounts[i]
		}
		d := document(amounts...)
		d.DiscountCentavos, d.FreightCentavos = random.Int64N(sum), random.Int64N(sum+1)
		shares, totals, ok := d.Allocate()
		if !ok || len(shares) != len(amounts) || totals.Products != sum || totals.Document != sum-d.DiscountCentavos+d.FreightCentavos {
			t.Fatal("totals")
		}
		discount, freight := int64(0), int64(0)
		for i, s := range shares {
			if s.Discount < 0 || s.Discount > amounts[i] || s.Freight < 0 || s.Freight > amounts[i] {
				t.Fatal("share above its line")
			}
			discount, freight = discount+s.Discount, freight+s.Freight
		}
		if discount != d.DiscountCentavos || freight != d.FreightCentavos {
			t.Fatal("lost centavo")
		}
	}
}

func TestDocumentRefusals(t *testing.T) {
	if !document(1000, 2000).Valid() {
		t.Fatal("valid document refused")
	}
	for name, change := range map[string]func(*Document){
		"layout":          func(d *Document) { d.Layout = "SIMPLES_RESALE_ITEMS_V2" },
		"unassessed":      func(d *Document) { d.Layout = ItemsAssessedV1 },
		"line in head":    func(d *Document) { d.Head.SKU = "ITEM-0" },
		"scenario":        func(d *Document) { d.Head.Scenario = ScenarioPreRTC },
		"no item":         func(d *Document) { d.Items = nil },
		"fuel":            func(d *Document) { d.Items[1].Profile.NCM = "27101259" },
		"zero item":       func(d *Document) { d.Items[1].AmountCentavos = 0 },
		"no payment":      func(d *Document) { d.Payments = nil },
		"paid less":       func(d *Document) { d.Payments[0].AmountCentavos-- },
		"paid more":       func(d *Document) { d.Payments[0].AmountCentavos++ },
		"second overpays": func(d *Document) { d.Payments = append(d.Payments, Payment{Method: Cash, AmountCentavos: 1}) },
		"negative payment": func(d *Document) {
			d.Payments = []Payment{{Method: Cash, AmountCentavos: 3001}, {Method: Pix, AmountCentavos: -1}}
		},
		"method":     func(d *Document) { d.Payments[0].Method = "BOLETO" },
		"free goods": func(d *Document) { d.DiscountCentavos, d.Payments[0].AmountCentavos = 3000, 0 },
		"negative":   func(d *Document) { d.DiscountCentavos, d.Payments[0].AmountCentavos = -1, 3001 },
		"freight":    func(d *Document) { d.FreightCentavos, d.Payments[0].AmountCentavos = 3001, 6001 },
		"many items": func(d *Document) {
			*d = document(make([]int64, MaxItems+1)...)
			for i := range d.Items {
				d.Items[i].AmountCentavos = 1
			}
			d.Payments[0].AmountCentavos = MaxItems + 1
		},
		"total": func(d *Document) { *d = document(1_000_000_000_000, 1) },
	} {
		d := document(1000, 2000)
		change(&d)
		if d.Valid() || d.AccessKey() != "" {
			t.Errorf("%s accepted", name)
		}
	}
}

// The MT and national limits use the final value, after discount.
func TestDocumentConsumerLimits(t *testing.T) {
	retail := func(discount int64, cpf string, amounts ...int64) Document {
		d := document(amounts...)
		d.Head.Model, d.Head.BuyerCNPJ, d.Head.BuyerAddress, d.Head.BuyerCPF = "65", "", Address{}, cpf
		d.DiscountCentavos = discount
		d.Payments[0].AmountCentavos -= discount
		return d
	}
	if d := retail(1, "", 60_000, 40_000); !d.Valid() || d.ConsumerRequired() {
		t.Fatal("99,999 centavos is below the limit")
	}
	if d := retail(0, "", 60_000, 40_000); d.Valid() || !d.ConsumerRequired() {
		t.Fatal("anonymous at the limit")
	}
	if d := retail(0, "52998224725", 60_000, 40_000); !d.Valid() {
		t.Fatal("identified at the limit")
	}
	if retail(0, "52998224725", 600_000, 400_000).Valid() {
		t.Fatal("address limit")
	}
	d := retail(0, "", 1000, 1000)
	d.FreightCentavos, d.Payments[0].AmountCentavos = 1, 2001
	if d.Valid() {
		t.Fatal("retail freight is a delivery")
	}
}

func rates(t *testing.T, inTotal bool) *tax.Table {
	t.Helper()
	e := tax.Evidence{Act: "SYNTHETIC rehearsal rate", Synthetic: true}
	year := tax.Period{From: "2026-01-01", Until: "2026-12-31"}
	table, err := tax.NewRehearsalTable(tax.Rows{
		Rates: []tax.RateRow{{Tax: tax.CBS, Jurisdiction: "BR", Period: year, Rate: 900_000, Evidence: e},
			{Tax: tax.IBSState, Jurisdiction: "51", Period: year, Rate: 100_000, Evidence: e}},
		Windows: []tax.Window{{Period: year, Components: []tax.Tax{tax.CBS, tax.IBSState}, Collection: tax.Conditional, InTotal: inTotal, Contributions: true, Evidence: e}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return table
}

// B-BR-FIS-263. The taxed value comes from the items and stays bound to them.
func TestDocumentAssessment(t *testing.T) {
	d := document(1000, 2000)
	d.Layout = ItemsAssessedV1
	d.DiscountCentavos, d.Payments[0].AmountCentavos = 300, 2700
	classes := []Classification{{"000", "000001"}, {"000", "000001"}}
	a, err := Assess(d, rates(t, false), classes, tax.DutiesMet, tax.HalfUp)
	if err != nil {
		t.Fatal(err)
	}
	d.Assessment = a
	line, class := a.Line(1)
	if !d.Valid() || a.Base() != 2700 || line.Base != 1800 || class.CST != "000" || a.Totals()[0].Displayed != 24 {
		t.Fatal("assessment", a.Totals())
	}
	changed := d
	changed.DiscountCentavos, changed.Payments = 301, []Payment{{Method: Cash, AmountCentavos: 2699}}
	simples := d
	simples.Layout = ItemsSimplesV1
	if changed.Valid() || simples.Valid() {
		t.Fatal("assessment used for another document")
	}
	// The amount stays the same, so only the item itself tells the two apart.
	for name, change := range map[string]func(*Document){
		"sku":         func(d *Document) { d.Items[1].SKU = "ITEM-9" },
		"ncm":         func(d *Document) { d.Items[1].Profile.NCM = "94036000" },
		"description": func(d *Document) { d.Items[1].Profile.Description = "Outra mesa" },
		"gtin":        func(d *Document) { d.Items[1].Profile.GTIN = "00203043" },
		"unit":        func(d *Document) { d.Items[1].Unit = "KG" },
		"quantity":    func(d *Document) { d.Items[1].QuantityMilli = 2000 },
		"day":         func(d *Document) { d.Head.IssuedAt = d.Head.IssuedAt.AddDate(0, 0, -1) },
		"order":       func(d *Document) { slices.Reverse(d.Items) },
	} {
		other := d
		other.Items = slices.Clone(d.Items)
		change(&other)
		stale := other.Assessment
		if other.Valid() || other.AccessKey() != "" {
			t.Errorf("%s: a changed document kept the old taxes", name)
		}
		if other.Assessment, err = Assess(other, rates(t, false), classes, tax.DutiesMet, tax.HalfUp); err != nil || !other.Valid() || other.Assessment == stale {
			t.Errorf("%s: a new assessment refused: %v", name, err)
		}
	}
	// The assessment keeps its own copy of the items.
	d.Items[1].SKU = "ITEM-9"
	if d.Valid() {
		t.Fatal("a change in place kept the old taxes")
	}
	d.Items[1].SKU = "ITEM-1"
	if !d.Valid() {
		t.Fatal("the assessed items were refused")
	}
	if text := fmt.Sprintf("%v %+v %#v", *a, a, *a); strings.Contains(text, "ITEM") || strings.Contains(text, "mesa") {
		t.Fatal("unredacted assessment", text)
	}
	for name, run := range map[string]func() (*Assessment, error){
		"in total":    func() (*Assessment, error) { return Assess(d, rates(t, true), classes, tax.DutiesMet, tax.HalfUp) },
		"class count": func() (*Assessment, error) { return Assess(d, rates(t, false), classes[:1], tax.DutiesMet, tax.HalfUp) },
		"class": func() (*Assessment, error) {
			return Assess(d, rates(t, false), []Classification{{"000", "000001"}, {"200", "200001"}}, tax.DutiesMet, tax.HalfUp)
		},
		"duties":   func() (*Assessment, error) { return Assess(d, rates(t, false), classes, "", tax.HalfUp) },
		"rounding": func() (*Assessment, error) { return Assess(d, rates(t, false), classes, tax.DutiesMet, "") },
		"table":    func() (*Assessment, error) { return Assess(d, nil, classes, tax.DutiesMet, tax.HalfUp) },
	} {
		a, err := run()
		var refusal *tax.Refusal
		if a != nil || !errors.As(err, &refusal) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
