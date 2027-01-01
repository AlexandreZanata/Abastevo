package domain

import (
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp2Fueling.lean.
func TestLeanEmp2FuelingArithmetic(t *testing.T) {
	type in struct {
		Product, Unit   string
		Quantity, Paid  int64
		Discount, Price *int64
	}
	type out struct {
		Gross                int64
		Expected, Difference *int64
		Derived, Warning     string
	}
	text := func(n *int64) *string {
		if n == nil {
			return nil
		}
		s := strconv.FormatInt(*n, 10)
		return &s
	}
	leancontract.Replay(t, "emp2/fueling-arithmetic", func(c in) out {
		quantity, err := NewQuantity(ProductCode(c.Product), Unit(c.Unit), *text(&c.Quantity))
		if err != nil {
			t.Fatal(err)
		}
		amounts, err := NewAmounts(*text(&c.Paid), text(c.Discount), text(c.Price), nil)
		if err != nil {
			t.Fatal(err)
		}
		candidate := Candidate{input: CandidateInput{Quantity: quantity, Amounts: amounts}}
		got, err := Reconcile(candidate)
		if err != nil {
			t.Fatal(err)
		}
		// What was entered stays as it was, and a discount that was not given stays absent.
		after := candidate.input.Amounts.Snapshot()
		if after.Paid != c.Paid || (after.Discount == nil) != (c.Discount == nil) || (after.UnitPrice == nil) != (c.Price == nil) {
			t.Error("the entered amounts changed")
		}
		return out{got.Gross, got.Expected, got.Difference, got.Derived, got.Warning}
	})
}
