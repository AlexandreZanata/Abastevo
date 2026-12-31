package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanVehiclesWeatherCopy(t *testing.T) {
	type step struct {
		Wait   int64
		Source string
	}
	type out struct {
		Shown         string
		Asked, Spoken int32
	}
	leancontract.Replay(t, "vehicles/weather-copy", func(steps []step) []out {
		now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		alert := Alert{ID: "a", EndsAt: now.Add(240 * time.Hour), Municipalities: []string{"4106902"}}
		source := &fakeSource{alerts: []Alert{alert}}
		spoken := int32(0)
		weather := &Weather{
			Source: source, Now: func() time.Time { return now },
			Trouble: func(context.Context, error) { spoken++ },
		}
		var answers []out
		for _, s := range steps {
			now = now.Add(time.Duration(s.Wait) * time.Second)
			source.err, source.unreadable = nil, 0
			switch s.Source {
			case "DOWN":
				source.err = errors.New("down")
			case "LEAVES_OUT":
				source.unreadable = 1
			}
			got, err := weather.ForMunicipality(context.Background(), "4106902")
			answer := out{Shown: "CURRENT", Asked: source.calls.Load(), Spoken: spoken}
			switch {
			case errors.Is(err, ErrWeatherUnavailable):
				answer.Shown = "UNAVAILABLE"
			case err != nil || len(got.Alerts) != 1:
				t.Fatalf("%+v %v", got, err)
			case got.Stale:
				answer.Shown = "STALE"
			}
			answers = append(answers, answer)
		}
		return answers
	})
}
