package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractAmountText(t *testing.T) {
	type in struct{ Kind, Text string }
	parsers := map[string]func(string) (int64, error){
		"TOTAL": ParseCentavos, "QUANTITY": ParseQuantityMilli, "PRICE": ParseUnitPriceMilliBRL,
	}
	leancontract.Replay(t, "money/amount-text", func(c in) *int64 {
		value, err := parsers[c.Kind](c.Text)
		if err != nil {
			return nil
		}
		return &value
	})
}

func TestLeanContractReconcile(t *testing.T) {
	type in struct {
		Paid, Quantity, Price, Discount *int64
		Unit                            string
	}
	type out struct {
		Paid, Gross, Expected, Difference *int64
		Derived, Unknown                  string
		Warning                           bool
	}
	leancontract.Replay(t, "money/reconcile", func(c in) *out {
		got, err := Reconcile(Record{PaidCentavos: c.Paid, QuantityMilli: c.Quantity, UnitPriceMilliBRL: c.Price,
			DiscountCentavos: c.Discount, Unit: c.Unit, SourcePriceText: "6.4900"})
		if err != nil {
			return nil
		}
		if got.SourcePriceText != "6.4900" || got.Warning != "" && got.Warning != "ARITHMETIC_MISMATCH" {
			t.Errorf("%+v: the source text or the warning is %q, %q", c, got.SourcePriceText, got.Warning)
		}
		return &out{Paid: got.PaidCentavos, Gross: got.GrossCentavos, Expected: got.ExpectedCentavos,
			Difference: got.DifferenceCentavos, Derived: got.DerivedPriceMilliBRL, Unknown: got.Unknown,
			Warning: got.Warning != ""}
	})
}

func TestLeanContractAllocate(t *testing.T) {
	type in struct {
		Source  *int64
		Orders  []int64
		Weights []*int64
	}
	type out struct {
		Answer           string
		Orders, Centavos []int64
	}
	leancontract.Replay(t, "money/allocate", func(c in) out {
		lines := make([]Line, len(c.Orders))
		for i := range lines {
			lines[i] = Line{Order: c.Orders[i], Weight: c.Weights[i]}
		}
		answer := out{Answer: "parts", Orders: []int64{}, Centavos: []int64{}}
		got, err := Allocate(c.Source, lines)
		if err != nil {
			answer.Answer = "refused"
		} else if got.Unknown != "" {
			answer.Answer = got.Unknown
		}
		for _, part := range got.Parts {
			answer.Orders, answer.Centavos = append(answer.Orders, part.Order), append(answer.Centavos, part.Centavos)
		}
		return answer
	})
}
