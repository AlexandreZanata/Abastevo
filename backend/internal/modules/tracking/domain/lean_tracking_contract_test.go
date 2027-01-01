package domain

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are contracts/lean/Abastevo/Rules/TrackingLive.lean and TrackingDistance.lean: an instant is a number of
// seconds and a place is a number of metres to the north of one point.

func TestLeanTrackingFreshnessLimits(t *testing.T) {
	type in struct {
		Age        *int64
		Fresh, Old int64
	}
	leancontract.Replay(t, "tracking/freshness-limits", func(c in) string {
		var position LivePosition
		now := leanSecond(1000)
		if c.Age != nil {
			next, err := AdvanceLivePosition(position, LiveFix{CollectedAt: now, ReceivedAt: now, Accuracy: 5})
			if err != nil {
				t.Fatal(err)
			}
			position, now = next, now.Add(time.Duration(*c.Age)*time.Second)
		}
		freshness, age, err := EvaluateFreshness(position, now, FreshnessLimits{CurrentSeconds: c.Fresh, StaleSeconds: c.Old})
		if errors.Is(err, ErrInvalid) {
			return "REFUSED"
		}
		if err != nil || (age == nil) != (c.Age == nil) || age != nil && *age != *c.Age {
			t.Errorf("%+v: age %v, %v", c, age, err)
		}
		return string(freshness)
	})
}

// leanAlert is the alert of the models; REFUSED and QUIET are texts there.
func leanAlert(t *testing.T, kind AlertKind, alert *OperationalAlert, err error) any {
	t.Helper()
	switch {
	case errors.Is(err, ErrInvalid) && alert == nil:
		return "REFUSED"
	case err != nil:
		t.Fatal(err)
	case alert == nil:
		return "QUIET"
	}
	if alert.Kind != kind || alert.TripID != "trip" || alert.SessionID != "session" || alert.UnitID != "unit" {
		t.Errorf("the alert is of something else: %+v", *alert)
	}
	return map[string]any{"anchor": float64(alert.AnchorAt.Unix() - leanEpoch), "duration": float64(alert.DurationSeconds)}
}

func TestLeanTrackingStaleAlert(t *testing.T) {
	type in struct {
		Progress, Recording bool
		Opened, Latest      *int64
		Now, Limit          int64
	}
	leancontract.Replay(t, "tracking/stale-alert", func(c in) any {
		var opened time.Time
		if c.Opened != nil {
			opened = leanSecond(*c.Opened)
		}
		alert, err := EvaluateStaleTracker("trip", "session", "unit", c.Progress, c.Recording, opened,
			leanSecondOf(c.Latest), leanSecond(c.Now), c.Limit)
		if alert != nil && (!alert.ObservedAt.Equal(leanSecond(c.Now)) || alert.ThresholdSeconds != c.Limit) {
			t.Errorf("%+v: the alert states another instant or another limit: %+v", c, *alert)
		}
		return leanAlert(t, AlertStaleTracker, alert, err)
	})
}

func TestLeanTrackingLongStop(t *testing.T) {
	type stop struct {
		Place    float64
		At       int64
		Coarse   bool
		Accuracy int32
	}
	type in struct {
		Fixes      []stop
		Now, Limit int64
	}
	const unitsPerMetre = 180 * 1e7 / (math.Pi * EarthRadiusMetres)
	leancontract.Replay(t, "tracking/long-stop", func(c in) any {
		var fixes []TrackFix
		for _, f := range c.Fixes {
			fixes = append(fixes, TrackFix{At: leanSecond(f.At), Lat: int32(math.Round(f.Place * unitsPerMetre)),
				Accuracy: f.Accuracy, Coarse: f.Coarse})
		}
		alert, err := EvaluateLongStop("trip", "session", "unit", fixes, leanSecond(c.Now), c.Limit)
		if alert != nil && (!alert.ObservedAt.Equal(leanSecond(c.Now)) || alert.ThresholdSeconds != c.Limit ||
			alert.RadiusMetres != 200) {
			t.Errorf("%+v: the alert states another instant, limit or radius: %+v", c, *alert)
		}
		return leanAlert(t, AlertLongStop, alert, err)
	})
}

func TestLeanTrackingFourDistances(t *testing.T) {
	type source struct {
		Kind    DistanceKind
		Status  SourceStatus
		Reason  DistanceReason
		Metres  int64
		Quality Quality
	}
	type in struct {
		Odometer, GPS, Planned, Estimate source
		Metres, Percent                  int64
	}
	type out struct {
		Apart      []int64
		Basis      string
		Travelled  *int64
		Signal     string
		Difference *int64
	}
	leancontract.Replay(t, "tracking/four-distances", func(c in) *out {
		o, g, p, e := DistanceSource(c.Odometer), DistanceSource(c.GPS), DistanceSource(c.Planned), DistanceSource(c.Estimate)
		limits, err := NewThresholds(c.Metres, c.Percent)
		if err == nil {
			var d Distances
			if d, err = EvaluateDistances(o, g, p, e, limits); err == nil {
				if d.Odometer != o || d.GPS != g || d.Planned != p || d.Estimate != e || d.Divergence.Thresholds != limits {
					t.Errorf("%+v: a source came back changed: %+v", c, d)
				}
				answer := &out{Apart: []int64{d.Odometer.Metres, d.GPS.Metres, d.Planned.Metres, d.Estimate.Metres}}
				metres, basis, known := d.Travelled.Value()
				if answer.Basis = string(basis); known {
					answer.Travelled = &metres
				} else if answer.Basis = string(d.Travelled.Reason); d.Travelled.Metres != 0 {
					t.Errorf("%+v: an unknown distance has %d metres", c, d.Travelled.Metres)
				}
				if answer.Signal = string(d.Divergence.Status); d.Divergence.Status == DivergenceNotEvaluated {
					answer.Signal = string(d.Divergence.Reason)
				} else if answer.Difference = &d.Divergence.Difference; d.Divergence.Odometer != o.Metres ||
					d.Divergence.GPS != g.Metres {
					t.Errorf("%+v: the signal states other values: %+v", c, d.Divergence)
				}
				return answer
			}
		}
		if !errors.Is(err, ErrDistanceInput) {
			t.Fatal(err)
		}
		return nil
	})
}

// The model is contracts/lean/Abastevo/Rules/TrackingTrack.lean: one step of its grid is about eleven metres here.
func TestLeanTrackingFenceShape(t *testing.T) {
	type in struct {
		Radius  int32
		Corners [][2]int32
	}
	leancontract.Replay(t, "tracking/fence-shape", func(c in) bool {
		fence := GeofenceSpec{Name: "Synthetic yard", OnEnter: true, Kind: GeofencePolygon}
		if c.Corners == nil {
			fence.Kind, fence.CenterLat, fence.CenterLon, fence.RadiusMetres = GeofenceCircle, 1000, 1000, c.Radius
		}
		for _, corner := range c.Corners {
			fence.Vertices = append(fence.Vertices, Point{Lat: 1000 * (1 + corner[1]), Lon: 1000 * (1 + corner[0])})
		}
		err := fence.Validate()
		if err != nil && !errors.Is(err, ErrGeofenceInvalidGeometry) {
			t.Fatal(err)
		}
		return err == nil
	})
}
