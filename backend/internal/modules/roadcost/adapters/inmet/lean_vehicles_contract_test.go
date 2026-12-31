package inmet

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanVehiclesWeatherParse(t *testing.T) {
	type out struct {
		Alerts  int
		LeftOut int `json:"left_out"`
	}
	leancontract.Replay(t, "vehicles/weather-parse", func(kinds []string) *out {
		forms := []string{}
		for i, kind := range kinds {
			form := map[string][]string{
				"GOOD": {readable}, "CLOSED": {closed, closedBare}, "UNREADABLE": {undated, otherType},
			}[kind]
			forms = append(forms, form[i%len(form)])
		}
		reading, err := Parse(documentOf(forms...))
		if errors.Is(err, ErrSource) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		return &out{Alerts: len(reading.Alerts), LeftOut: reading.Unreadable}
	})
}
