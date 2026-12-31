package domain

import (
	"math"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models count seconds from this instant.
func leanSecond(at int64) time.Time { return time.Unix(1_780_000_000+at, 0).UTC() }

func TestLeanContractLivePosition(t *testing.T) {
	type in struct {
		Fixes           [][2]int64
		Now, Fresh, Old int64
	}
	type out struct {
		Fix, Contact *int64
		Revision     int64
		Freshness    string
	}
	second := func(at time.Time) *int64 {
		value := at.Unix() - 1_780_000_000
		return &value
	}
	leancontract.Replay(t, "core/live-position", func(c in) out {
		position := LivePosition{TripID: "trip"}
		for _, fix := range c.Fixes {
			next, err := AdvanceLivePosition(position, LiveFix{
				CollectedAt: leanSecond(fix[0]), ReceivedAt: leanSecond(fix[1]), Lat: int32(fix[0] % 1000), Accuracy: 10,
			})
			if err != nil {
				t.Fatal(err)
			}
			position = next
		}
		answer := out{Revision: position.Revision}
		if position.Fix != nil {
			answer.Fix = second(position.Fix.CollectedAt)
			// The place is the one of that instant, not of the last delivery.
			if int64(position.Fix.Lat) != *answer.Fix%1000 {
				t.Errorf("%+v: the place of another fix", c)
			}
		}
		if position.LastCommunicationAt != nil {
			answer.Contact = second(*position.LastCommunicationAt)
		}
		freshness, _, err := EvaluateFreshness(position, leanSecond(c.Now), FreshnessLimits{CurrentSeconds: c.Fresh, StaleSeconds: c.Old})
		if (err != nil) != (freshness == "") {
			t.Errorf("%+v: %q with %v", c, freshness, err)
		}
		answer.Freshness = string(freshness)
		return answer
	})
}

func TestLeanContractTripDistances(t *testing.T) {
	type in struct {
		Odometer *int64
		Gps      struct {
			Quality string
			Metres  int64
		}
		Metres, Percent int64
	}
	type out struct {
		Signal, Reason, Basis string
		Difference, Travelled *int64
	}
	leancontract.Replay(t, "core/trip-distances", func(c in) out {
		odometer := DistanceSource{Kind: KindOdometer, Status: SourceInsufficient, Reason: ReasonNoFinalReading}
		if c.Odometer != nil {
			odometer = DistanceSource{Kind: KindOdometer, Status: SourceOK, Metres: *c.Odometer}
		}
		gps := DistanceSource{Kind: KindGPS, Status: SourceOK, Metres: c.Gps.Metres, Quality: Quality(c.Gps.Quality)}
		switch c.Gps.Quality {
		case "":
			gps = DistanceSource{Kind: KindGPS, Status: SourceInsufficient, Reason: ReasonNoTrack}
		case "WITHHELD":
			gps = DistanceSource{Kind: KindGPS, Status: SourceWithheld}
		}
		planned := DistanceSource{Kind: KindPlanned, Status: SourceOK, Metres: 7}
		estimate := DistanceSource{Kind: KindEstimate, Status: SourceOK, Metres: 11}
		got, err := EvaluateDistances(odometer, gps, planned, estimate, Thresholds{Metres: c.Metres, Percent: c.Percent})
		if err != nil {
			t.Fatal(err)
		}
		if got.Odometer != odometer || got.GPS != gps || got.Planned != planned || got.Estimate != estimate {
			t.Errorf("%+v: a source changed: %+v", c, got)
		}
		answer := out{Signal: string(got.Divergence.Status), Reason: string(got.Divergence.Reason)}
		if got.Divergence.Status != DivergenceNotEvaluated {
			answer.Difference = &got.Divergence.Difference
		}
		if metres, basis, ok := got.Travelled.Value(); ok {
			answer.Travelled, answer.Basis = &metres, string(basis)
		}
		return answer
	})
}

func TestLeanContractFence(t *testing.T) {
	type in struct {
		Radius, Dwell   int32
		OnEnter, OnExit bool
		Now             int64
		Fixes           []struct {
			Time, Distance int64
			Accuracy       int32
			Coarse         bool
		}
	}
	type out struct {
		Kind string
		Time int64
		Late bool
	}
	leancontract.Replay(t, "core/fence", func(c in) []out {
		fence := GeofenceSpec{
			ID: "fence", Name: "Fence", Kind: GeofenceCircle, RadiusMetres: c.Radius,
			OnEnter: c.OnEnter, OnExit: c.OnExit, DwellSeconds: c.Dwell, Enabled: true,
		}
		if err := fence.Validate(); err != nil {
			t.Fatal(err)
		}
		var fixes []TrackFix
		for _, f := range c.Fixes {
			// North of the centre; one unit is about one centimetre.
			lat := math.Round(float64(f.Distance) / EarthRadiusMetres * 180 / math.Pi * 1e7)
			fixes = append(fixes, TrackFix{At: leanSecond(f.Time), Lat: int32(lat), Accuracy: f.Accuracy, Coarse: f.Coarse})
		}
		events, state := EvaluateGeofence(fence, "trip", "session", GeofenceState{}, fixes, leanSecond(c.Now))
		// The state carries the crossing from one batch to the next.
		if half := len(fixes) / 2; half > 0 {
			first, middle := EvaluateGeofence(fence, "trip", "session", GeofenceState{}, fixes[:half], leanSecond(c.Now))
			second, last := EvaluateGeofence(fence, "trip", "session", middle, fixes[half:], leanSecond(c.Now))
			if len(first)+len(second) != len(events) || last != state {
				t.Errorf("%+v: two batches answer another thing", c)
			}
		}
		answers := []out{}
		for _, e := range events {
			answers = append(answers, out{Kind: string(e.Kind), Time: e.FixAt.Unix() - 1_780_000_000, Late: e.LateSuppressed})
		}
		return answers
	})
}
