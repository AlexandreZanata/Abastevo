package portalgen

import (
	"slices"
	"strconv"
	"strings"
)

// B-BR-SEO-72. Keep the same integer bounds as the browser, including
// multiplication by up to 1,000 litres and rounding up to whole cents.
const maxBudgetInteger int64 = 1<<53 - 1

type budgetReference struct {
	Price int64
	Cost  string
	Count int
}

type fuelBudget struct {
	Prices      string
	Total       int
	Mean, Limit budgetReference
}

// cityFuelBudget uses the latest observations of one city and product,
// before fuelStationRows limits the table. Only prices reach the widget.
func cityFuelBudget(row summaryRow, current []observation) *fuelBudget {
	n := len(current)
	if n < 10 || row.Stations != n || row.Insufficient || !row.HasMean || row.Unit != "L" {
		return nil
	}
	switch row.Code {
	case parityGasoline, parityEthanol, "GASOLINE_ADDITIVED", "DIESEL_S10", "DIESEL_S500":
	default:
		return nil
	}
	prices := make([]int64, 0, n)
	seen := make(map[string]bool, n)
	var sum int64
	for _, obs := range current {
		p := obs.price
		v := p.AmountMilliBRL
		if p.StationID == "" || seen[p.StationID] || p.FuelProduct != row.Code || p.Unit != row.Unit || p.Currency != "BRL" ||
			v <= 0 || v > (maxBudgetInteger-9)/1000 || v > (maxBudgetInteger-int64(n))/2-sum {
			return nil
		}
		seen[p.StationID] = true
		sum += v
		prices = append(prices, v)
	}
	slices.Sort(prices)
	mean, ok := sampleMean(sum, n)
	if !ok || mean != row.Mean || prices[0] != row.Min || prices[n-1] != row.Max {
		return nil
	}
	var values strings.Builder
	for i, v := range prices {
		if i > 0 {
			values.WriteByte(',')
		}
		values.WriteString(strconv.FormatInt(v, 10))
	}
	// The static example is 40 L. At this volume every thousandth of
	// a real per litre contributes exactly four cents to the total.
	reference := func(price int64) budgetReference {
		count, _ := slices.BinarySearch(prices, price+1)
		return budgetReference{Price: price, Cost: brlCents(4 * price), Count: count}
	}
	return &fuelBudget{Prices: values.String(), Total: n, Mean: reference(mean), Limit: reference(prices[n-1-n/10])}
}
