package ledger

import (
	"math/big"
	"testing"
)

func returnSource(t *testing.T, kind Kind, before Balance, quantity, face int64) Posting {
	t.Helper()
	p, err := Apply(before, Command{Kind: kind, QuantityMilli: quantity, AmountCentavos: face})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// B-BR-FIS-275. Stock changed after the sale. The third return finishes
// the original revenue and cost exactly, independently of the new average.
func TestCustomerReturnByQuantity(t *testing.T) {
	source := returnSource(t, Sale, Balance{3000, 41}, 3000, 100)
	base, stock := Balance{3000, 100}, Balance{2000, 900}
	remaining := base
	for i, pair := range [][2]int64{{33, 14}, {34, 13}, {33, 14}} {
		face, cost := pair[0], pair[1]
		got, err := ReturnByQuantity(stock, source, base, remaining, 1000)
		want := Posting{Kind: CustomerReturn, Before: stock, After: Balance{stock.QuantityMilli + 1000, stock.ValueCentavos + cost},
			QuantityDeltaMilli: 1000, ValueDeltaCentavos: cost, RevenueCentavos: -face, CostCentavos: -cost,
			AcquiredBefore: remaining, AcquiredAfter: Balance{remaining.QuantityMilli - 1000, remaining.ValueCentavos - face}}
		if err != nil || got != want || !got.Kind.QuantityReturn() {
			t.Fatalf("part %d: %+v, %v", i, got, err)
		}
		remaining, stock = got.AcquiredAfter, got.After
	}
	if remaining != (Balance{}) || stock != (Balance{5000, 941}) {
		t.Fatal(remaining, stock)
	}
}

// B-BR-FIS-276. The latest corrected face controls the credit, while stock
// leaves at the current average. The difference belongs to adjustment only.
func TestSupplierReturnByQuantity(t *testing.T) {
	source := returnSource(t, Purchase, Balance{}, 3000, 137)
	base, stock := Balance{2000, 100}, Balance{2000, 120}
	got, err := ReturnByQuantity(stock, source, base, base, 1000)
	want := Posting{Kind: SupplierReturn, Before: stock, After: Balance{1000, 60}, QuantityDeltaMilli: -1000,
		ValueDeltaCentavos: -60, AdjustmentCentavos: -10, AcquiredBefore: base, AcquiredAfter: Balance{1000, 50}}
	if err != nil || got != want || !got.Kind.QuantityReturn() {
		t.Fatal(got, err)
	}
	got, err = ReturnByQuantity(Balance{1000, 41}, source, base, got.AcquiredAfter, 1000)
	if err != nil || got.AdjustmentCentavos != 9 || got.After != (Balance{}) || got.AcquiredAfter != (Balance{}) {
		t.Fatal(got, err)
	}
}

// A half-cent rounds up, leaving units with zero face for a later return.
// Compare both kinds with an independent integer oracle, including products
// that overflow int64 before division.
func TestReturnByQuantityResiduals(t *testing.T) {
	for _, b := range []Balance{{2, 1}, {101, 17}, {MaxQuantityMilli, MaxValueCentavos - 7}} {
		rounded := func(n int64) int64 {
			v := new(big.Int).Mul(big.NewInt(b.ValueCentavos), big.NewInt(n))
			v.Add(v, big.NewInt(b.QuantityMilli/2))
			return v.Div(v, big.NewInt(b.QuantityMilli)).Int64()
		}
		for _, kind := range []Kind{Sale, Purchase} {
			stock := b
			if kind == Purchase {
				stock = Balance{}
			}
			source := returnSource(t, kind, stock, b.QuantityMilli, b.ValueCentavos)
			remaining := b
			stock = source.After
			for remaining.QuantityMilli > 0 {
				q := min(remaining.QuantityMilli, max(1, b.QuantityMilli/13))
				got, err := ReturnByQuantity(stock, source, b, remaining, q)
				after := remaining.QuantityMilli - q
				want := Balance{after, b.ValueCentavos - rounded(b.QuantityMilli-after)}
				if err != nil || got.AcquiredAfter != want || got.AcquiredBefore != remaining {
					t.Fatal(b, kind, remaining, got, err)
				}
				if kind == Sale && (got.CostCentavos != want.ValueCentavos-remaining.ValueCentavos || got.RevenueCentavos != got.CostCentavos) ||
					kind == Purchase && got.AdjustmentCentavos != remaining.ValueCentavos-want.ValueCentavos+got.ValueDeltaCentavos {
					t.Fatal("unreconciled return", got)
				}
				remaining, stock = got.AcquiredAfter, got.After
			}
			if stock != source.Before {
				t.Fatal("residual", stock, source)
			}
		}
	}
}

func TestReturnByQuantityRefusals(t *testing.T) {
	base := Balance{3, 100}
	sale := returnSource(t, Sale, Balance{3, 41}, 3, 100)
	buy := returnSource(t, Purchase, Balance{}, 3, 100)
	service := returnSource(t, Service, Balance{}, 0, 100)
	corrupt := sale
	corrupt.CostCentavos++
	for _, c := range []struct {
		stock      Balance
		source     Posting
		base, left Balance
		q          int64
		want       error
	}{
		{base, service, base, base, 1, ErrInvalid},
		{base, corrupt, base, base, 1, ErrInvalid},
		{base, sale, base, base, 0, ErrInvalid},
		{base, buy, base, base, -1, ErrInvalid},
		{base, buy, base, base, MaxQuantityMilli + 1, ErrInvalid},
		{base, sale, Balance{3, 99}, Balance{3, 99}, 1, ErrInvalid},
		{base, buy, Balance{3, 0}, Balance{3, 0}, 1, ErrInvalid},
		{base, buy, base, Balance{4, 100}, 1, ErrInvalid},
		{base, sale, base, Balance{2, 66}, 1, ErrInvalid},
		{base, buy, base, Balance{1, 33}, 2, ErrStale},
		{base, sale, base, Balance{}, 1, ErrStale},
		{Balance{1, 1}, buy, base, base, 2, ErrInsufficientStock},
		{Balance{MaxQuantityMilli, 1}, sale, base, base, 1, ErrInvalid},
		{Balance{1, MaxValueCentavos}, sale, base, base, 1, ErrInvalid},
	} {
		if got, err := ReturnByQuantity(c.stock, c.source, c.base, c.left, c.q); err != c.want || got != (Posting{}) {
			t.Errorf("%+v: %+v %v", c, got, err)
		}
	}
	if Return.QuantityReturn() || Sale.QuantityReturn() || Correction.QuantityReturn() {
		t.Fatal("unrelated kind")
	}
}
