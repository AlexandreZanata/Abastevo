package portalgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

func TestCityFuelBudgetUsesFullSampleAndCountsTies(t *testing.T) {
	t.Parallel()
	// The two highest observations lie beyond the station list limit.
	out := generatePricePortal(t, func(stations *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
		base := (*stations)[0]
		for i := 0; i < 204; i++ {
			s := base
			s.StationID = ppID(1000 + i)
			s.DisplayName = fmt.Sprintf("POSTO %04d", i)
			*stations = append(*stations, s)
			amount := int64(6250)
			if i >= 176 {
				amount = 6900
			}
			if i >= 202 {
				amount = 7100
			}
			*prices = append(*prices, enterpriseexport.Price{
				StationID: s.StationID, PriceID: fmt.Sprintf("extra-%d", i), RevisionID: ppID(903),
				AmountMilliBRL: amount, Currency: "BRL", Unit: "L", CollectedOn: "2026-10-13", FuelProduct: parityGasoline,
			})
		}
	})
	body := readPortal(t, out, "precos/gasolina-comum/mt/cuiaba/index.html")
	for _, want := range []string{`data-fuel-budget="6000,6100,6200,6250,`, `,6900,7100,7100"`, `data-budget-controls hidden`, `href="#postos-pesquisados"`, `id="postos-pesquisados"`, `data-budget-guide hidden`, "Quanto reservar para abastecer?", "R$ 276,00", "208 de 210 postos", "R$ 6,900/L", "11/10/2026 a 17/10/2026"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, route := range []string{"precos/gasolina-comum/mt/", "precos/etanol/mt/cuiaba/", "precos/mt/cuiaba/"} {
		if strings.Contains(readPortal(t, out, route+"index.html"), "data-fuel-budget") {
			t.Errorf("unexpected comparison in %s", route)
		}
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
}

func TestCityFuelBudgetEligibilityAndRounding(t *testing.T) {
	t.Parallel()
	row := summaryRow{Code: parityGasoline, Unit: "L", Stations: 10, HasMean: true, Mean: 6001, Min: 6000, Max: 6001}
	items := make([]observation, 10)
	for i := range items {
		items[i].price = enterpriseexport.Price{StationID: ppID(i + 1), FuelProduct: row.Code, Currency: "BRL", Unit: "L", AmountMilliBRL: 6000 + int64(i%2)}
	}
	for _, fuel := range []string{parityGasoline, parityEthanol, "GASOLINE_ADDITIVED", "DIESEL_S10", "DIESEL_S500"} {
		current := row
		current.Code = fuel
		prices := append([]observation(nil), items...)
		for i := range prices {
			prices[i].price.FuelProduct = fuel
		}
		got := cityFuelBudget(current, prices)
		if got == nil || got.Mean.Price != 6001 || got.Mean.Cost != "R$ 240,04" || got.Limit.Count != 10 || got.Limit != got.Mean {
			t.Fatalf("%s: got %+v", fuel, got)
		}
	}
	for name, change := range map[string]func(*summaryRow, []observation){
		"missing mean":   func(r *summaryRow, _ []observation) { r.HasMean = false },
		"wrong count":    func(r *summaryRow, _ []observation) { r.Stations++ },
		"wrong summary":  func(r *summaryRow, _ []observation) { r.Mean-- },
		"wrong unit":     func(_ *summaryRow, v []observation) { v[0].price.Unit = "M3" },
		"wrong currency": func(_ *summaryRow, v []observation) { v[0].price.Currency = "USD" },
		"mixed products": func(_ *summaryRow, v []observation) { v[0].price.FuelProduct = parityEthanol },
		"outside study": func(r *summaryRow, v []observation) {
			r.Code = "GASOLINE_PREMIUM_GRADE"
			for i := range v {
				v[i].price.FuelProduct = r.Code
			}
		},
		"missing price":     func(_ *summaryRow, v []observation) { v[0].price.AmountMilliBRL = 0 },
		"overflow":          func(_ *summaryRow, v []observation) { v[0].price.AmountMilliBRL = maxBudgetInteger },
		"duplicate station": func(_ *summaryRow, v []observation) { v[0].price.StationID = v[1].price.StationID },
	} {
		current := row
		prices := append([]observation(nil), items...)
		change(&current, prices)
		if got := cityFuelBudget(current, prices); got != nil {
			t.Errorf("%s: unexpected result %+v", name, got)
		}
	}
	row.Stations = 9
	row.Mean = 6000
	if got := cityFuelBudget(row, items[:9]); got != nil {
		t.Fatal("nine stations must not show a budget")
	}
}
