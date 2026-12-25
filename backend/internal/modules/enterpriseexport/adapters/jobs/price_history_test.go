package jobs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

type fakeSeries struct {
	officialapp.CityWeekSeriesReader
	weeks []officialapp.SeriesWeek
}

func (f fakeSeries) SeriesWeeks(context.Context, string, int) ([]officialapp.SeriesWeek, error) {
	return f.weeks, nil
}

func TestPriceHistoryKeyFollowsTheWeeks(t *testing.T) {
	key := func(weeks ...officialapp.SeriesWeek) string {
		got, err := priceHistoryKey(t.Context(), fakeSeries{weeks: weeks}, "2026-12-19")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	week := officialapp.SeriesWeek{SurveyStart: "2026-12-13", SurveyEnd: "2026-12-19", RevisionID: "a"}
	replaced := week
	replaced.RevisionID = "b"
	if key() != "" {
		t.Error("no weeks, but a key")
	}
	first, again := key(week), key(week)
	if first == "" || first != again || first == key(replaced) || first == key(week, replaced) {
		t.Error("the key does not follow the weeks")
	}
}

// Without the series the durable state and the job key stay as before.
func TestStateAndJobKeyWithoutPriceHistory(t *testing.T) {
	raw, err := json.Marshal(State{SchemaVersion: StateSchemaVersion})
	if err != nil || strings.Contains(string(raw), "price_history") {
		t.Errorf("state = %s, %v", raw, err)
	}
	if got := withHistoryKey("base", ""); got != "base" {
		t.Errorf("job key = %s", got)
	}
	if got := withHistoryKey("base", "one"); got == "base" || got == withHistoryKey("base", "two") {
		t.Errorf("job key = %s", got)
	}
}
