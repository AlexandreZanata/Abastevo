package tax

import (
	"math/big"
	"slices"
	"strconv"
)

// Allocate splits a discount in proportion to nonnegative line values. The
// largest remainder receives each spare centavo and the first line wins a
// tie. No line receives more than its own value (B-BR-FIS-158).
func Allocate(discount Money, values []Money) ([]Money, error) {
	if len(values) == 0 || len(values) > maxLines {
		return nil, refuse(InvalidInput, "values")
	}
	if !discount.valid() {
		return nil, refuse(OutOfRange, "discount")
	}
	var total Money
	for _, value := range values {
		if !value.valid() {
			return nil, refuse(OutOfRange, "values")
		}
		total += value
	}
	if total > MaxMoney {
		return nil, refuse(OutOfRange, "values")
	}
	if discount > total {
		return nil, refuse(NegativeBase, "discount")
	}
	shares := make([]Money, len(values))
	if discount == 0 {
		return shares, nil
	}
	type rest struct {
		index int
		value *big.Int
	}
	left, rests := discount, make([]rest, len(values))
	for i, value := range values {
		product := new(big.Int).Mul(big.NewInt(int64(discount)), big.NewInt(int64(value)))
		quotient, remainder := product.QuoRem(product, big.NewInt(int64(total)), new(big.Int))
		shares[i], rests[i] = Money(quotient.Int64()), rest{i, remainder}
		left -= shares[i]
	}
	slices.SortStableFunc(rests, func(a, b rest) int { return b.value.Cmp(a.value) })
	for i := range int(left) {
		shares[rests[i].index]++
	}
	return shares, nil
}

type Amount struct {
	Tax   Tax
	Value Money
}

// Declared holds values read from a document, never corrected here.
type Declared struct {
	Lines         [][]Amount
	Totals        []Amount
	DocumentTotal Money
}

// Difference reports a mismatch even inside the accepted tolerance.
type Difference struct {
	Path               string
	Declared, Expected Money
	Tolerated          bool
}

// Reconcile compares displayed taxes, declared line sums and the document
// total separately. It never balances one value with another.
func Reconcile(expected Result, declared Declared, tolerance Money) ([]Difference, error) {
	if tolerance != 0 && tolerance != 1 {
		return nil, refuse(InvalidInput, "tolerance")
	}
	if len(expected.Lines) == 0 || len(declared.Lines) != len(expected.Lines) {
		return nil, refuse(MissingComponent, "lines")
	}
	var differences []Difference
	compare := func(path string, got, want Money) {
		if got != want {
			gap := max(got-want, want-got)
			differences = append(differences, Difference{path, got, want, gap <= tolerance})
		}
	}
	if !declared.DocumentTotal.valid() {
		return nil, refuse(OutOfRange, "document_total")
	}
	sums := make([]Money, len(expected.Totals))
	for i, line := range expected.Lines {
		field := "lines." + strconv.Itoa(i+1)
		if err := matches(declared.Lines[i], expected.Totals, field); err != nil {
			return nil, err
		}
		for j, component := range line.Components {
			value := find(declared.Lines[i], component.Tax)
			sums[j] += value
			compare(field+"."+string(component.Tax), value, component.Displayed)
		}
	}
	if err := matches(declared.Totals, expected.Totals, "totals"); err != nil {
		return nil, err
	}
	for j, total := range expected.Totals {
		value := find(declared.Totals, total.Tax)
		compare("sum."+string(total.Tax), value, sums[j])
		compare("totals."+string(total.Tax), value, total.Displayed)
	}
	compare("document_total", declared.DocumentTotal, expected.DocumentTotal)
	return differences, nil
}

func matches(amounts []Amount, totals []Total, field string) error {
	if len(amounts) != len(totals) {
		return refuse(MissingComponent, field)
	}
	for _, total := range totals {
		if !slices.ContainsFunc(amounts, func(a Amount) bool { return a.Tax == total.Tax }) {
			return refuse(MissingComponent, field)
		}
	}
	for _, amount := range amounts {
		if !amount.Value.valid() {
			return refuse(OutOfRange, field)
		}
	}
	return nil
}

func find(amounts []Amount, tax Tax) Money {
	for _, amount := range amounts {
		if amount.Tax == tax {
			return amount.Value
		}
	}
	return 0
}
