package goods

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/tax"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func leanDay(day, second, nano, offset int) time.Time {
	return time.Date(day/10000, time.Month(day/100%100), day%100, 0, 0, second, nano, time.FixedZone("", offset))
}

func TestLeanContractScenario(t *testing.T) {
	leancontract.Replay(t, "fis3/scenario", func(days []int) (names []string) {
		for _, day := range days {
			first, last := ScenarioAt(leanDay(day, 0, 0, -14400)), ScenarioAt(leanDay(day, 86399, 999_999_999, -14400))
			if first != last {
				t.Error("two scenarios on one day", day)
			}
			names = append(names, first)
		}
		return names
	})
}

func TestLeanContractGoodsText(t *testing.T) {
	leancontract.Replay(t, "fis3/goods-text", func(c struct {
		Texts []string
		Least []int
	}) (lists [][]bool) {
		for _, least := range c.Least {
			var list []bool
			for _, s := range c.Texts {
				list = append(list, text(s, least))
			}
			lists = append(lists, list)
		}
		return lists
	})
}

func TestLeanContractConsumerDocument(t *testing.T) {
	leancontract.Replay(t, "fis3/consumer-document", func(c struct {
		Issuer    string
		Documents []string
	}) (list []bool) {
		for _, d := range c.Documents {
			list = append(list, ConsumerDocument(d, c.Issuer))
		}
		return list
	})
}

func TestLeanContractUnitPrice(t *testing.T) {
	leancontract.Replay(t, "fis3/unit-price", func(pairs [][2]int64) (list []string) {
		for _, p := range pairs {
			list = append(list, Snapshot{QuantityMilli: p[0], AmountCentavos: p[1]}.UnitPrice())
		}
		return list
	})
}

// leanSnapshot is the declared sale of a case. A head has no line at all.
type leanSnapshot struct {
	Scenario, Model, Code, Name, Issuer, Registration string
	Day, Second, Nano, Offset, Series, Number         int
	Buyer, Person, SKU, Unit                          string
	Place                                             [4]string
	BuyerPlace                                        [4]string `json:"buyer_place"`
	Quantity, Amount                                  int64
	Description, Origin, NCM, CEST                    string
}

func leanPlace(p [4]string) Address {
	return Address{PostalCode: p[0], Street: p[1], Number: p[2], District: p[3]}
}

func (s leanSnapshot) snapshot() Snapshot {
	return Snapshot{Scenario: s.Scenario, Model: s.Model, NumericCode: s.Code, IssuedAt: leanDay(s.Day, s.Second, s.Nano, s.Offset),
		Series: s.Series, Number: s.Number, IssuerName: s.Name, IssuerCNPJ: s.Issuer, IssuerIE: s.Registration, BuyerCNPJ: s.Buyer,
		BuyerCPF: s.Person, IssuerAddress: leanPlace(s.Place), BuyerAddress: leanPlace(s.BuyerPlace), SKU: s.SKU, Unit: s.Unit,
		QuantityMilli: s.Quantity, AmountCentavos: s.Amount,
		Profile: product.Profile{Description: s.Description, Origin: s.Origin, GTIN: "SEM GTIN", NCM: s.NCM, CEST: s.CEST}}
}

func TestLeanContractGoodsSnapshot(t *testing.T) {
	type out struct {
		Valid    bool   `json:"valid"`
		Required bool   `json:"required"`
		Key      string `json:"key"`
	}
	leancontract.Replay(t, "fis3/goods-snapshot", func(c leanSnapshot) out {
		s := c.snapshot()
		return out{s.Valid(), s.ConsumerRequired(), s.AccessKey()}
	})
}

type leanDocument struct {
	Layout string
	Head   leanSnapshot
	Items  []struct {
		SKU, Unit, NCM   string
		Quantity, Amount int64
	}
	Discount, Freight int64
	Payments          []struct {
		Method string
		Amount int64
	}
}

func (c leanDocument) document() Document {
	d := Document{Layout: Layout(c.Layout), Head: c.Head.snapshot(), DiscountCentavos: c.Discount, FreightCentavos: c.Freight}
	if c.Head.NCM == "" {
		d.Head.Profile = product.Profile{}
	}
	for _, i := range c.Items {
		d.Items = append(d.Items, Item{SKU: i.SKU, Unit: i.Unit, QuantityMilli: i.Quantity, AmountCentavos: i.Amount,
			Profile: product.Profile{Description: "Mesa", Origin: "0", GTIN: "SEM GTIN", NCM: i.NCM}})
	}
	for _, p := range c.Payments {
		d.Payments = append(d.Payments, Payment{Method: Method(p.Method), AmountCentavos: p.Amount})
	}
	return d
}

func leanRates(t *testing.T, inTotal bool, last int) *tax.Table {
	t.Helper()
	e := tax.Evidence{Act: "Synthetic act 1", Synthetic: true}
	span := tax.Period{From: "2026-01-01", Until: tax.Date(leanDay(last, 0, 0, 0).Format(time.DateOnly))}
	table, err := tax.NewRehearsalTable(tax.Rows{
		Rates: []tax.RateRow{{Tax: tax.CBS, Jurisdiction: "BR", Period: span, Rate: 900_000, Evidence: e},
			{Tax: tax.IBSState, Jurisdiction: "51", Period: span, Rate: 100_000, Evidence: e}},
		Windows: []tax.Window{{Period: span, Components: []tax.Tax{tax.CBS, tax.IBSState}, Collection: tax.Conditional, InTotal: inTotal,
			Contributions: true, Evidence: e}}})
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestLeanContractGoodsDocument(t *testing.T) {
	type out struct {
		Shares   [][2]int64 `json:"shares"`
		Totals   []int64    `json:"totals"`
		Required bool       `json:"required"`
		Valid    bool       `json:"valid"`
		Refusal  string     `json:"refusal"`
		Taxed    []int64    `json:"taxed"`
	}
	leancontract.Replay(t, "fis3/goods-document", func(c struct {
		Document         leanDocument
		Source           *leanDocument
		InTotal          bool `json:"in_total"`
		Last             int
		Classes          [][2]string
		Duties, Rounding string
	}) out {
		answer := out{Shares: [][2]int64{}, Totals: []int64{}, Taxed: []int64{}}
		d := c.Document.document()
		if c.Source != nil {
			var classes []Classification
			for _, x := range c.Classes {
				classes = append(classes, Classification{x[0], x[1]})
			}
			a, err := Assess(c.Source.document(), leanRates(t, c.InTotal, c.Last), classes, tax.Duties(c.Duties), tax.Rounding(c.Rounding))
			var refusal *tax.Refusal
			if errors.As(err, &refusal) {
				answer.Refusal = string(refusal.Code) + " " + refusal.Field
			} else if err != nil {
				t.Fatal("unknown refusal", err)
			} else {
				answer.Taxed = append(answer.Taxed, int64(a.Base()))
				for _, x := range a.Totals() {
					answer.Taxed = append(answer.Taxed, int64(x.Displayed))
				}
			}
			d.Assessment = a
		}
		if shares, totals, ok := d.Allocate(); ok {
			for _, s := range shares {
				answer.Shares = append(answer.Shares, [2]int64{s.Discount, s.Freight})
			}
			answer.Totals = []int64{totals.Products, totals.Discount, totals.Freight, totals.Document}
		}
		answer.Required, answer.Valid = d.ConsumerRequired(), d.Valid()
		if answer.Valid != (d.AccessKey() != "") {
			t.Fatal("a refused document has a key")
		}
		return answer
	})
}
