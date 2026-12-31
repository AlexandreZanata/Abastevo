package domain

import (
	"errors"
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractQuantityUnit(t *testing.T) {
	type in struct {
		Product ProductCode
		Unit    Unit
		Amount  int64
	}
	leancontract.Replay(t, "fuelings/quantity-unit", func(c in) string {
		q, err := NewQuantity(c.Product, c.Unit, strconv.FormatInt(c.Amount, 10))
		if err == nil {
			if q.Product().Code() != c.Product || q.Product().Unit() != c.Unit {
				t.Errorf("%s became %s in %s", c.Product, q.Product().Code(), q.Product().Unit())
			}
			return strconv.FormatInt(q.Amount(), 10)
		}
		if errors.Is(err, ErrUnitMismatch) {
			return "UNIT"
		}
		// The product and the range share one error.
		if _, unknown := Lookup(c.Product); unknown != nil {
			return "UNKNOWN"
		}
		return "RANGE"
	})
}

func TestLeanContractPurchasedTotal(t *testing.T) {
	type item struct {
		Product ProductCode
		Amount  int64
	}
	type out struct {
		Products       map[ProductCode]int64
		Category, Unit string
		Total          int64
	}
	leancontract.Replay(t, "fuelings/purchased-total", func(c []item) out {
		var items []Quantity
		for _, i := range c {
			product, err := Lookup(i.Product)
			if err != nil {
				t.Fatal(err)
			}
			q, err := NewQuantity(i.Product, product.Unit(), strconv.FormatInt(i.Amount, 10))
			if err != nil {
				t.Fatal(err)
			}
			items = append(items, q)
		}
		groups, err := SumByProduct(items)
		if err != nil {
			t.Fatal(err)
		}
		answer := out{Products: map[ProductCode]int64{}}
		for _, g := range groups {
			answer.Products[g.Product()] = g.Amount().Int64()
		}
		if total, err := SumCompatible(items); err == nil {
			answer.Category, answer.Unit, answer.Total = string(total.Category()), string(total.Unit()), total.Amount().Int64()
		}
		return answer
	})
}

func TestLeanContractAmounts(t *testing.T) {
	type in struct {
		Quantity, Paid  int64
		Discount, Price *int64
	}
	type out struct {
		Gross                int64
		Expected, Difference *int64
		Warns                bool
	}
	text := func(n *int64) *string {
		if n == nil {
			return nil
		}
		s := strconv.FormatInt(*n, 10)
		return &s
	}
	leancontract.Replay(t, "fuelings/amounts", func(c in) out {
		quantity, err := NewQuantity(DieselS10, "L", *text(&c.Quantity))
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
		// The paid total stays what was entered (BR-MONEY-004).
		if candidate.input.Amounts.Snapshot().Paid != c.Paid {
			t.Errorf("the paid total changed")
		}
		return out{Gross: got.Gross, Expected: got.Expected, Difference: got.Difference, Warns: got.Warning == ArithmeticMismatch}
	})
}
