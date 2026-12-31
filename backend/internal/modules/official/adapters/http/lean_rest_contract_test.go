package http

import (
	"net/url"
	"strings"
	"testing"
	"time"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-AGENT-01: the figures that a reader of the simple answer receives.
func TestLeanContractFuelAnswer(t *testing.T) {
	type in struct{ Areas [][5]int64 }
	type out struct {
		Status    string  `json:"status"`
		Stations  int64   `json:"stations"`
		Mean      *string `json:"mean"`
		Lowest    *string `json:"lowest"`
		Highest   *string `json:"highest"`
		Cited     bool    `json:"cited"`
		CitesMean bool    `json:"citesMean"`
	}
	leancontract.Replay(t, "rest/fuel-answer", func(c in) out {
		var result application.RankingResult
		for _, a := range c.Areas {
			result.Areas = append(result.Areas, application.AreaAggregate{
				MeanNumerator: a[0], MeanDenominator: a[1], Observations: a[2], MinMilliBrl: a[3], MaxMilliBrl: a[4],
			})
		}
		got := wireFuelAnswer(fuelQuestion{}, result, time.Unix(0, 0))
		answer := out{Status: got.Status, Stations: got.Stations, Mean: got.Mean, Lowest: got.Min, Highest: got.Max}
		if got.Citation != nil {
			answer.Cited = true
			answer.CitesMean = strings.Contains(*got.Citation, " Média calculada pelo Abastevo.")
		}
		return answer
	})
}

// B-BR-AGENT-01: what an address asks for, or the parameter that is wrong in it.
func TestLeanContractFuelQuestion(t *testing.T) {
	type in struct {
		Readable, Other   bool
		Fuel, State, City []string
	}
	type out struct {
		Fuel    string     `json:"fuel"`
		Area    *[3]any    `json:"area"`
		Refused *[2]string `json:"refused"`
	}
	handler := FuelAnswerHandler{city: func(ibge, uf string) (string, string) {
		if uf == "" {
			return "", ""
		}
		return "Cidade " + ibge, "/precos/" + strings.ToLower(uf) + "/cidade/"
	}}
	text := func(value *string) any {
		if value == nil {
			return nil
		}
		return *value
	}
	leancontract.Replay(t, "rest/fuel-question", func(c in) out {
		values := url.Values{}
		for name, list := range map[string][]string{"fuel": c.Fuel, "state": c.State, "city": c.City} {
			if len(list) > 0 {
				values[name] = list
			}
		}
		if c.Other {
			values["limit"] = []string{"1"}
		}
		raw := values.Encode()
		if !c.Readable {
			raw += "&%zz"
		}
		got, refused := handler.question(raw)
		if refused != nil {
			return out{Refused: &[2]string{refused.field, refused.code}}
		}
		// The ranking is asked for the same product and the same area as the answer names.
		if g := got.query.Geography; got.query.Product.Fuel != got.fuel.Code || g.Level != got.area.Level ||
			got.area.UF != nil && g.UF != *got.area.UF || got.area.IBGECode != nil && g.IBGECode != *got.area.IBGECode {
			t.Fatalf("the ranking is asked for something else: %+v", got)
		}
		return out{Fuel: got.fuel.Code, Area: &[3]any{got.area.Level, text(got.area.UF), text(got.area.IBGECode)}}
	})
}
