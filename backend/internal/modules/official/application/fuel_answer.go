package application

import (
	"slices"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// AnswerFuelName is a product of the simple answer (B-BR-AGENT-01): its wire
// code, the name that people read and the word of its page address.
type AnswerFuelName struct{ Code, Name, Slug string }

var answerFuels = []AnswerFuelName{
	{"GASOLINE_REGULAR", "Gasolina comum", "gasolina-comum"},
	{"GASOLINE_ADDITIVED", "Gasolina aditivada", "gasolina-aditivada"},
	{"GASOLINE_PREMIUM_GRADE", "Gasolina Podium", "gasolina-premium"},
	{"ETHANOL", "Etanol hidratado", "etanol"},
	{"DIESEL_S10", "Diesel S10", "diesel-s10"},
	{"DIESEL_S500", "Diesel S500", "diesel-s500"},
	{"CNG", "GNV (gás natural veicular)", "gnv"},
	{"LPG_P13", "GLP (gás de cozinha)", "glp"},
}

// everydayFuels are the only other words: what a person means by each of them
// is written in the rule, and the answer names the product.
var everydayFuels = []struct{ word, code string }{
	{"gasolina", "GASOLINE_REGULAR"}, {"alcool", "ETHANOL"}, {"diesel", "DIESEL_S10"}, {"gas-de-cozinha", "LPG_P13"},
}

// FindAnswerFuel reads a product code, a page word or an everyday word.
func FindAnswerFuel(word string) (AnswerFuelName, bool) {
	for _, everyday := range everydayFuels {
		if everyday.word == word {
			word = everyday.code
		}
	}
	for _, fuel := range answerFuels {
		if word == fuel.Code || word == fuel.Slug {
			return fuel, true
		}
	}
	return AnswerFuelName{}, false
}

// AnswerFuelWords lists every word that FindAnswerFuel knows.
func AnswerFuelWords() []string {
	var codes, words []string
	for _, fuel := range answerFuels {
		codes, words = append(codes, fuel.Code), append(words, fuel.Slug)
	}
	for _, everyday := range everydayFuels {
		words = append(words, everyday.word)
	}
	return slices.Concat(codes, words)
}

// StateName returns the name of a state from its two capital letters.
func StateName(uf string) (string, bool) {
	name, ok := rankingStates[uf]
	return name, ok
}

// FuelAnswerQuery asks the ranking for the area means behind one answer: a city
// when ibge is given, a state when only uf is, Brazil by state without both.
func FuelAnswerQuery(fuel, uf, ibge string) RankingQuery {
	geography, group := RankingGeography{Level: "COUNTRY", Country: "BR"}, "STATE"
	switch {
	case ibge != "":
		geography, group = RankingGeography{Level: "MUNICIPALITY", Country: "BR", UF: uf, IBGECode: ibge}, "MUNICIPALITY"
	case uf != "":
		geography = RankingGeography{Level: "STATE", Country: "BR", UF: uf}
	}
	return RankingQuery{
		Version: 1, Kind: "PRICE_RANKING", PolicyVersion: "mex-exploration-v1",
		Source:    RankingSourceQuery{Kind: "ANP_WEEKLY"},
		Product:   RankingProduct{Fuel: fuel, Unit: rankingUnits[fuel]},
		Condition: RankingCondition{Kind: "STANDARD"},
		Geography: geography,
		Metric:    RankingMetric{Kind: "AREA_MEAN", GroupBy: group, Sort: "ASC", Weighting: "ELIGIBLE_SOURCE_OBSERVATIONS"},
		Limit:     100, // more than the states, so one page is the whole country
	}
}

const (
	FuelAnswerOK          = "OK"
	FuelAnswerSmallSample = "SMALL_SAMPLE"
	FuelAnswerNoData      = "NO_DATA"
)

// FuelAnswer is one fuel in one area. The figures count only as far as Status
// says: a small sample has no mean and an area without a price has none.
type FuelAnswer struct {
	Status                                 string
	Stations                               int64
	MeanMilliBrl, MinMilliBrl, MaxMilliBrl int64
}

// AnswerFuel joins the areas of one ranking page. Each station counts once, so
// Brazil is the sum of its states and never a mean of means.
func AnswerFuel(areas []AreaAggregate) FuelAnswer {
	if len(areas) == 0 {
		return FuelAnswer{Status: FuelAnswerNoData}
	}
	answer := FuelAnswer{Status: FuelAnswerSmallSample, MinMilliBrl: areas[0].MinMilliBrl, MaxMilliBrl: areas[0].MaxMilliBrl}
	var sum int64
	for _, area := range areas {
		// The fraction is reduced: its denominator divides the station count.
		sum += area.MeanNumerator * (area.Observations / area.MeanDenominator)
		answer.Stations += area.Observations
		answer.MinMilliBrl = min(answer.MinMilliBrl, area.MinMilliBrl)
		answer.MaxMilliBrl = max(answer.MaxMilliBrl, area.MaxMilliBrl)
	}
	if answer.Stations >= domain.MinCityStations {
		answer.Status = FuelAnswerOK
		answer.MeanMilliBrl = (2*sum + answer.Stations) / (2 * answer.Stations) // half up (B-BR-SEO-10)
	}
	return answer
}
