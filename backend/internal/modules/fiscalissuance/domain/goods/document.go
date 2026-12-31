package goods

import (
	"slices"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/tax"
)

// Layout names one frozen composition of a document with several items
// (B-BR-FIS-260). Any change to its bytes needs a new name.
type Layout string

const (
	// ItemsSimplesV1 keeps the reviewed Simples resale treatment.
	ItemsSimplesV1 Layout = "SIMPLES_RESALE_ITEMS_V1"
	// ItemsAssessedV1 carries CBS and IBS from the tax engine. No reviewed
	// rate table exists, so no route or worker can request it.
	ItemsAssessedV1 Layout = "ORDINARY_ASSESSED_ITEMS_V1"
)

const (
	MaxItems    = 20
	MaxPayments = 4
)

// Item is one recorded sale. AmountCentavos is its value before the shares
// of the document discount and freight.
type Item struct {
	private
	SKU, Unit                     string
	QuantityMilli, AmountCentavos int64
	Profile                       product.Profile
}

type Method string

const (
	Cash   Method = "CASH"
	Pix    Method = "PIX"
	Credit Method = "CREDIT_CARD"
	Debit  Method = "DEBIT_CARD"
)

func (m Method) Valid() bool { return m == Cash || m == Pix || m == Credit || m == Debit }

// Electronic payments carry the acquirer group (MOC YA04-10).
func (m Method) Electronic() bool { return m != Cash }

// Payment has no field for an acquirer, a card or a customer. The serializer
// supplies fixed invented values, so real payment data cannot enter.
type Payment struct {
	private
	Method         Method
	AmountCentavos int64
}

// Document joins several items under one header. Head keeps its own line
// fields empty.
type Document struct {
	private
	Layout                            Layout
	Head                              Snapshot
	Items                             []Item
	DiscountCentavos, FreightCentavos int64
	Payments                          []Payment
	Assessment                        *Assessment
}

// Shares holds what one item receives of the document discount and freight.
type Shares struct{ Discount, Freight int64 }

// Totals are sums of the lines, never independent inputs.
type Totals struct{ Products, Discount, Freight, Document int64 }

func (d Document) sale(i Item) Snapshot {
	return Snapshot{SKU: i.SKU, Unit: i.Unit, QuantityMilli: i.QuantityMilli, AmountCentavos: i.AmountCentavos, Profile: i.Profile}
}

// UnitPrice follows the rounding of the document with one item.
func (i Item) UnitPrice() string {
	return Snapshot{QuantityMilli: i.QuantityMilli, AmountCentavos: i.AmountCentavos}.UnitPrice()
}

// Allocate splits the discount and the freight over the items in exact
// centavos (B-BR-FIS-261). It fails instead of moving a difference.
func (d Document) Allocate() ([]Shares, Totals, bool) {
	if len(d.Items) == 0 || len(d.Items) > MaxItems {
		return nil, Totals{}, false
	}
	values := make([]tax.Money, len(d.Items))
	var t Totals
	for i, item := range d.Items {
		if item.AmountCentavos <= 0 || item.AmountCentavos > ledger.MaxValueCentavos {
			return nil, Totals{}, false
		}
		values[i] = tax.Money(item.AmountCentavos)
		t.Products += item.AmountCentavos
	}
	t.Discount, t.Freight = d.DiscountCentavos, d.FreightCentavos
	if t.Discount < 0 || t.Discount >= t.Products || t.Freight < 0 || t.Freight > t.Products {
		return nil, Totals{}, false
	}
	discounts, err := tax.Allocate(tax.Money(t.Discount), values)
	if err != nil {
		return nil, Totals{}, false
	}
	freights, err := tax.Allocate(tax.Money(t.Freight), values)
	if err != nil {
		return nil, Totals{}, false
	}
	shares := make([]Shares, len(values))
	for i := range values {
		shares[i] = Shares{int64(discounts[i]), int64(freights[i])}
	}
	t.Document = t.Products - t.Discount + t.Freight
	return shares, t, t.Document <= ledger.MaxValueCentavos
}

// ConsumerRequired reports an anonymous model 65 document from the MT limit on.
func (d Document) ConsumerRequired() bool {
	_, t, ok := d.Allocate()
	return ok && d.Head.anonymous() && t.Document >= anonymousBelow
}

func (d Document) Valid() bool {
	h := d.Head
	if h.SKU != "" || h.Unit != "" || h.QuantityMilli != 0 || h.AmountCentavos != 0 || h.Profile != (product.Profile{}) {
		return false
	}
	shares, t, ok := d.Allocate()
	if !ok || !h.header() || !h.parties(t.Document) {
		return false
	}
	// A retail document with freight is a delivery, which this layout lacks
	// (MOC X02-10).
	if h.Model == "65" && t.Freight != 0 {
		return false
	}
	for _, item := range d.Items {
		if !d.sale(item).line() {
			return false
		}
	}
	if len(d.Payments) == 0 || len(d.Payments) > MaxPayments {
		return false
	}
	paid := int64(0)
	for _, p := range d.Payments {
		if !p.Method.Valid() || p.AmountCentavos <= 0 || p.AmountCentavos > t.Document-paid {
			return false
		}
		paid += p.AmountCentavos
	}
	if paid != t.Document {
		return false
	}
	switch d.Layout {
	case ItemsSimplesV1:
		return d.Assessment == nil
	case ItemsAssessedV1:
		return d.Assessment.matches(d, shares)
	default:
		return false
	}
}

// AccessKey builds the simulated key of a valid document.
func (d Document) AccessKey() string {
	if !d.Valid() {
		return ""
	}
	return d.Head.key()
}

// Classification is the reviewed CST and cClassTrib of one item.
type Classification struct{ CST, Class string }

// Assessment binds one result of the tax engine to the items and the lines it
// was calculated from. Only Assess creates it.
type Assessment struct {
	private
	items     []Item
	operation tax.Operation
	result    tax.Result
	classes   []Classification
}

// Assess calculates CBS and IBS from the items themselves, so that the taxed
// value cannot differ from the document (B-BR-FIS-263). It accepts only a
// 2026 window in which both taxes stay outside the document total.
func Assess(d Document, table *tax.Table, classes []Classification, duties tax.Duties, rounding tax.Rounding) (*Assessment, error) {
	shares, _, ok := d.Allocate()
	if !ok || table == nil || len(classes) != len(d.Items) {
		return nil, &tax.Refusal{Code: tax.InvalidInput, Field: "document"}
	}
	op := tax.Operation{Date: tax.Date(d.Head.IssuedAt.Format("2006-01-02")), State: "51", City: "5107925", Regime: tax.Ordinary,
		Duties: duties, Rounding: rounding, Lines: d.lines(shares)}
	for _, c := range classes {
		// Only full taxation. Every other class needs groups this layout lacks.
		if c != (Classification{"000", "000001"}) {
			return nil, &tax.Refusal{Code: tax.UnsupportedTreatment, Field: "classification"}
		}
	}
	result, err := table.Calculate(op)
	if err != nil {
		return nil, err
	}
	if op.Date > "2026-12-31" || result.DocumentTotal != result.Net {
		return nil, &tax.Refusal{Code: tax.UnsupportedDate, Field: "window"}
	}
	return &Assessment{items: slices.Clone(d.Items), operation: op, result: result, classes: slices.Clone(classes)}, nil
}

func (d Document) lines(shares []Shares) []tax.Line {
	lines := make([]tax.Line, len(d.Items))
	for i, item := range d.Items {
		lines[i] = tax.Line{Treatment: tax.OnValue, Price: tax.Money(item.AmountCentavos),
			Additions: tax.Money(shares[i].Freight), Discount: tax.Money(shares[i].Discount)}
	}
	return lines
}

// matches compares the whole items, because another product, unit or quantity
// at the same price can have other taxes (B-BR-FIS-263).
func (a *Assessment) matches(d Document, shares []Shares) bool {
	return a != nil && slices.Equal(a.items, d.Items) && string(a.operation.Date) == d.Head.IssuedAt.Format("2006-01-02") &&
		slices.Equal(a.operation.Lines, d.lines(shares))
}

// Line returns the components and class of one item.
func (a *Assessment) Line(i int) (tax.LineResult, Classification) {
	return a.result.Lines[i], a.classes[i]
}

func (a *Assessment) Totals() []tax.Total { return a.result.Totals }

// Base adds the taxable base of every line.
func (a *Assessment) Base() tax.Money {
	var sum tax.Money
	for _, line := range a.result.Lines {
		sum += line.Base
	}
	return sum
}
