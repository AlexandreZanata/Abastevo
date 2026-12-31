package application

import (
	"context"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanPricesFigure struct {
	Sample Sample `json:"sample"`
	Milli  *int64 `json:"milli"`
	Word   string `json:"word"`
}

// The same figures stand in the three periods of a case.
func TestLeanPricesComparison(t *testing.T) {
	type in struct {
		Weeks     [3]int `json:"weeks"`
		Deviation *int64 `json:"deviation"`
		Earlier   *int64 `json:"earlier"`
		Mean      *int64 `json:"mean"`
		Last      int64  `json:"last"`
	}
	type out struct {
		Windows []leanPricesFigure `json:"windows"`
		Trend   leanPricesFigure   `json:"trend"`
		City    Sample             `json:"city"`
	}
	leancontract.Replay(t, "prices/comparison", func(c in) out {
		facts := storedComparisons{{
			StationID: "a", Weeks: c.Weeks, LastAmountMilli: c.Last, CityMean: c.Mean, CityStations: 3,
			Deviation: [3]*int64{c.Deviation, c.Deviation, c.Deviation}, EarlierMean: [3]*int64{c.Earlier, c.Earlier, c.Earlier},
		}}
		got, err := CompareStations(context.Background(), facts, []string{"a"})
		if err != nil {
			t.Fatal(err)
		}
		fuel := got[0].Fuels[0]
		if fuel.City.Stations != 3 {
			t.Errorf("the number of sellers in the city is not told: %+v", fuel.City)
		}
		answer := out{City: fuel.City.Sample}
		for _, window := range fuel.Windows {
			figure := leanPricesFigure{Sample: window.Sample, Milli: window.DeviationMilli}
			if window.Position != nil {
				figure.Word = string(*window.Position)
			}
			answer.Windows = append(answer.Windows, figure)
		}
		for i, trend := range fuel.City.Trend {
			figure := leanPricesFigure{Sample: trend.Sample, Milli: trend.ChangeMilli}
			if trend.Direction != nil {
				figure.Word = string(*trend.Direction)
			}
			if i == 0 {
				answer.Trend = figure
			} else if figure.Sample != answer.Trend.Sample || figure.Word != answer.Trend.Word {
				t.Errorf("trend %d = %+v, want %+v", i, figure, answer.Trend)
			}
		}
		return answer
	})
}
