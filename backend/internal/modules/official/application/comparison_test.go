package application

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

type storedComparisons []ComparisonFacts

func (s storedComparisons) Comparisons(context.Context, []string) ([]ComparisonFacts, error) {
	return s, nil
}

func TestComparisonShowsOnlyWhatHasEnoughSample(t *testing.T) {
	milli := func(n int64) *int64 { return &n }
	week := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	fact := ComparisonFacts{
		StationID: "a", Product: "ETHANOL", Unit: "L", MunicipalityCode: "5107602",
		SurveyStart: week, SurveyEnd: week.AddDate(0, 0, 6), LastAmountMilli: 4000, LastSurveyStart: week.AddDate(0, 0, -7),
		Weeks: [3]int{3, 5, 13}, Deviation: [3]*int64{milli(-150), milli(-120), milli(5)},
		EarlierMean: [3]*int64{milli(4000), nil, milli(4400)}, CityMean: milli(4150), CityStations: 9,
	}
	got, err := CompareStations(t.Context(), storedComparisons{fact}, []string{"b", "a"})
	if err != nil || len(got) != 2 || got[0].StationID != "b" || got[0].Fuels == nil || len(got[0].Fuels) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
	fuel := got[1].Fuels[0]
	if fuel.LastWeekStart != "2026-12-06" || fuel.WeekStart != "2026-12-13" || fuel.WeekEnd != "2026-12-19" {
		t.Errorf("weeks = %+v", fuel)
	}
	four, twelve, year := fuel.Windows[0], fuel.Windows[1], fuel.Windows[2]
	if four.Sample != Available || *four.DeviationMilli != -150 || *four.Position != domain.Below {
		t.Errorf("four weeks = %+v", four)
	}
	// Five of twelve weeks are one short: the figure must not leave the server.
	if twelve.Sample != InsufficientSample || twelve.DeviationMilli != nil || twelve.Position != nil || twelve.ObservedWeeks != 5 || twelve.RequiredWeeks != 6 {
		t.Errorf("twelve weeks = %+v", twelve)
	}
	if year.Sample != Available || *year.Position != domain.Equal {
		t.Errorf("year = %+v", year)
	}
	if fuel.City.Sample != Available || *fuel.City.MeanMilli != 4150 || fuel.City.Stations != 9 {
		t.Errorf("city = %+v", fuel.City)
	}
	if up := fuel.City.Trend[0]; *up.ChangeMilli != 150 || *up.Direction != domain.Rising {
		t.Errorf("four weeks before = %+v", up)
	}
	if none := fuel.City.Trend[1]; none.Sample != InsufficientSample || none.ChangeMilli != nil || none.Direction != nil {
		t.Errorf("twelve weeks before = %+v", none)
	}
	if down := fuel.City.Trend[2]; *down.Direction != domain.Falling {
		t.Errorf("a year before = %+v", down)
	}
	fact.CityMean, fact.CityStations = nil, 0
	got, _ = CompareStations(t.Context(), storedComparisons{fact}, []string{"a"})
	city := got[0].Fuels[0].City
	if city.Sample != InsufficientSample || city.MeanMilli != nil || city.Trend[0].Sample != InsufficientSample {
		t.Errorf("small city = %+v", city)
	}
}
