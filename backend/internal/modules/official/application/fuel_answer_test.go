package application

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

func TestAnswerFuelsAreTheProductsAndPageWordsOfTheSite(t *testing.T) {
	raw, err := os.ReadFile("../../../../../contracts/testdata/i18n/routes.json")
	if err != nil {
		t.Fatal(err)
	}
	var routes []struct{ Locale, Kind, Slug, Area, City string }
	if err := json.Unmarshal(raw, &routes); err != nil {
		t.Fatal(err)
	}
	pages := map[string]bool{}
	for _, route := range routes {
		if route.Locale == "pt-BR" && route.Kind == "prices" && route.Slug != "" {
			pages[route.Slug] = true
		}
	}
	if len(pages) != len(rankingUnits) {
		t.Fatalf("%d fuel pages, %d products", len(pages), len(rankingUnits))
	}
	seen := map[string]bool{}
	for slug := range pages {
		fuel, ok := FindAnswerFuel(slug)
		if !ok || rankingUnits[fuel.Code] == "" || fuel.Name == "" || seen[fuel.Code] {
			t.Errorf("%s = %+v, %v", slug, fuel, ok)
		}
		seen[fuel.Code] = true
		if same, ok := FindAnswerFuel(fuel.Code); !ok || same != fuel {
			t.Errorf("%s = %+v, want %+v", fuel.Code, same, fuel)
		}
	}
	for word, code := range map[string]string{"gasolina": "GASOLINE_REGULAR", "alcool": "ETHANOL", "etanol": "ETHANOL", "diesel": "DIESEL_S10",
		"gas-de-cozinha": "LPG_P13", "gasolina-premium": "GASOLINE_PREMIUM_GRADE"} {
		if fuel, ok := FindAnswerFuel(word); !ok || fuel.Code != code {
			t.Errorf("%s = %+v, want %s", word, fuel, code)
		}
	}
	for _, word := range []string{"", "Gasolina", "gasoline_regular", "GASOLINE_PREMIUM", "querosene", " etanol"} {
		if fuel, ok := FindAnswerFuel(word); ok {
			t.Errorf("%q = %+v, want unknown", word, fuel)
		}
	}
	for _, word := range AnswerFuelWords() {
		if _, ok := FindAnswerFuel(word); !ok {
			t.Errorf("the listed word %q is unknown", word)
		}
	}
	if words := AnswerFuelWords(); len(words) != 20 || len(slices.Compact(slices.Sorted(slices.Values(words)))) != len(words) {
		t.Errorf("words %v", words)
	}
	// Podium is the name that the site shows for this product.
	if fuel, _ := FindAnswerFuel("gasolina-premium"); !strings.Contains(fuel.Name, "Podium") {
		t.Errorf("name %q", fuel.Name)
	}
}

func TestStateNamesBelongToTheirLetters(t *testing.T) {
	capitals := map[string]string{"AC": "Rio Branco", "AL": "Maceió", "AP": "Macapá", "AM": "Manaus", "BA": "Salvador", "CE": "Fortaleza", "DF": "Brasília",
		"ES": "Vitória", "GO": "Goiânia", "MA": "São Luís", "MT": "Cuiabá", "MS": "Campo Grande", "MG": "Belo Horizonte", "PA": "Belém", "PB": "João Pessoa",
		"PR": "Curitiba", "PE": "Recife", "PI": "Teresina", "RJ": "Rio de Janeiro", "RN": "Natal", "RS": "Porto Alegre", "RO": "Porto Velho", "RR": "Boa Vista",
		"SC": "Florianópolis", "SP": "São Paulo", "SE": "Aracaju", "TO": "Palmas"}
	for uf, capital := range capitals {
		name, ok := StateName(uf)
		if !ok {
			t.Errorf("%s has no name", uf)
			continue
		}
		byLetters, _ := municipalities.Code(uf, capital)
		if byName, ok := municipalities.Code(name, capital); !ok || byName != byLetters {
			t.Errorf("%s is called %q, which is not that state", uf, name)
		}
	}
	for _, uf := range []string{"", "XX", "mt", "Mato Grosso"} {
		if name, ok := StateName(uf); ok {
			t.Errorf("%q = %q", uf, name)
		}
	}
}

func TestFuelAnswerQueryIsAValidRankingOfTheLatestSurvey(t *testing.T) {
	for _, c := range []struct{ uf, ibge, level, group string }{
		{"", "", "COUNTRY", "STATE"}, {"MT", "", "STATE", "STATE"}, {"MT", "5107925", "MUNICIPALITY", "MUNICIPALITY"},
	} {
		for code, unit := range rankingUnits {
			q, err := ValidateRanking(FuelAnswerQuery(code, c.uf, c.ibge))
			if err != nil {
				t.Fatalf("%s %s: %v", c.level, code, err)
			}
			if q.Source.SurveyWeekStart != "" || q.Product.Unit != unit || q.Geography.Level != c.level || q.Metric.GroupBy != c.group || q.Limit < len(rankingStates) {
				t.Errorf("%s %s: %+v", c.level, code, q)
			}
		}
	}
}

func answerFor(t *testing.T, uf, ibge string, cities ...MunicipalityAggregate) FuelAnswer {
	t.Helper()
	result, err := BuildRanking(FuelAnswerQuery("GASOLINE_REGULAR", uf, ibge), RankingData{Municipalities: cities})
	if err != nil {
		t.Fatal(err)
	}
	return AnswerFuel(result.Areas)
}

func TestFuelAnswerNeedsFiveStationsForAMean(t *testing.T) {
	city := func(sum, stations int64) MunicipalityAggregate {
		return MunicipalityAggregate{State: "MT", MunicipalityCode: "5107925", SumMilliBrl: sum, ObservationCount: stations, MinMilliBrl: 6250, MaxMilliBrl: 6890}
	}
	for _, c := range []struct {
		sum, stations int64
		status        string
		mean          int64
	}{
		{46490, 7, FuelAnswerOK, 6641},       // 6641.43
		{33002, 5, FuelAnswerOK, 6600},       // 6600.4
		{33003, 5, FuelAnswerOK, 6601},       // 6600.6
		{39615, 6, FuelAnswerOK, 6603},       // 6602.5 goes up
		{26000, 4, FuelAnswerSmallSample, 0}, //
		{6250, 1, FuelAnswerSmallSample, 0},  //
	} {
		got := answerFor(t, "MT", "5107925", city(c.sum, c.stations))
		if got.Status != c.status || got.MeanMilliBrl != c.mean || got.Stations != c.stations || got.MinMilliBrl != 6250 || got.MaxMilliBrl != 6890 {
			t.Errorf("%d by %d = %+v, want %s %d", c.sum, c.stations, got, c.status, c.mean)
		}
	}
	if got := answerFor(t, "MT", "5107925"); got != (FuelAnswer{Status: FuelAnswerNoData}) {
		t.Errorf("no price = %+v", got)
	}
}

// Brazil is the sum of its states, not the mean of their means.
func TestFuelAnswerOfBrazilWeighsEveryStation(t *testing.T) {
	got := answerFor(t, "", "",
		MunicipalityAggregate{State: "SP", MunicipalityCode: "3550308", SumMilliBrl: 60000, ObservationCount: 10, MinMilliBrl: 5800, MaxMilliBrl: 6200},
		MunicipalityAggregate{State: "SP", MunicipalityCode: "3509502", SumMilliBrl: 12000, ObservationCount: 2, MinMilliBrl: 5700, MaxMilliBrl: 6300},
		MunicipalityAggregate{State: "MT", MunicipalityCode: "5107925", SumMilliBrl: 7000, ObservationCount: 1, MinMilliBrl: 7000, MaxMilliBrl: 7000},
	)
	want := FuelAnswer{Status: FuelAnswerOK, Stations: 13, MeanMilliBrl: 6077, MinMilliBrl: 5700, MaxMilliBrl: 7000} // 79000/13
	if got != want {
		t.Fatalf("%+v, want %+v", got, want)
	}
}
