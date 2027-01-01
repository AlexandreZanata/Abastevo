package domain

import (
	"math/rand/v2"
	"testing"
	"time"
)

func TestEvaluateStaleTracker(t *testing.T) {
	t0 := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	if _, err := EvaluateStaleTracker("t", "s", "", true, true, t0, nil, t0, 299); err == nil {
		t.Fatal("threshold below 300s accepted")
	}
	if a, err := EvaluateStaleTracker("t", "s", "", true, false, t0, nil, t0.Add(2*time.Hour), DefaultStaleTrackerSeconds); err != nil || a != nil {
		t.Fatalf("suspended/non-recording session should not raise stale alert: %+v %v", a, err)
	}
	lastFix := t0.Add(10 * time.Minute)
	if a, err := EvaluateStaleTracker("t", "s", "u", true, true, t0, &lastFix, lastFix.Add(900*time.Second), DefaultStaleTrackerSeconds); err != nil || a != nil {
		t.Fatalf("at exact threshold 900s should not alert: %+v %v", a, err)
	}
	a, err := EvaluateStaleTracker("t", "s", "u", true, true, t0, &lastFix, lastFix.Add(901*time.Second), DefaultStaleTrackerSeconds)
	if err != nil || a == nil || a.Kind != AlertStaleTracker || a.DurationSeconds != 901 || !a.AnchorAt.Equal(lastFix) {
		t.Fatalf("expected stale tracker alert, got %+v %v", a, err)
	}
}

func TestEvaluateLongStop(t *testing.T) {
	t0 := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	baseLat, baseLon := int32(-235505200), int32(-466333080)
	far := pointOffsetNorthMetres(baseLat, baseLon, 500)
	near := pointOffsetNorthMetres(baseLat, baseLon, 40)
	fixes := []TrackFix{
		{At: t0, Lat: far.Lat, Lon: far.Lon, Accuracy: 8},
		{At: t0.Add(1 * time.Hour), Lat: baseLat, Lon: baseLon, Accuracy: 8},
		{At: t0.Add(3 * time.Hour), Lat: near.Lat, Lon: near.Lon, Accuracy: 8},
		{At: t0.Add(5 * time.Hour), Lat: baseLat, Lon: baseLon, Accuracy: 8},
	}

	// Current time 5 min after last fix -> triggers 4h long-stop alert anchored at t0+1h.
	a, err := EvaluateLongStop("t", "s", "u", fixes, t0.Add(5*time.Hour+5*time.Minute), DefaultLongStopSeconds)
	if err != nil || a == nil || a.Kind != AlertLongStop || !a.AnchorAt.Equal(t0.Add(1*time.Hour)) || a.DurationSeconds != 4*3600 {
		t.Fatalf("expected 4h long stop alert, got %+v %v", a, err)
	}

	// Old stop (>30 min before now) must not be reported as current.
	aOld, err := EvaluateLongStop("t", "s", "u", fixes, t0.Add(6*time.Hour), DefaultLongStopSeconds)
	if err != nil || aOld != nil {
		t.Fatalf("old stop raised as current: %+v %v", aOld, err)
	}
}

// BR-GPS-016/038: reading newest first and leaving the rest unread gives the
// alert of the whole session, with the same anchor. So does going on from the
// checkpoint of the batches before.
func TestStopCheckpointDecidesLikeTheWholeSession(t *testing.T) {
	now := time.Date(2026, 11, 18, 20, 0, 0, 0, time.UTC)
	raised, unread, resumed := 0, 0, 0
	for seed := range uint64(1500) {
		r := rand.New(rand.NewPCG(seed, 16))
		n, step := r.IntN(400), time.Duration(1+r.IntN(240))*time.Second
		fixes := make([]TrackFix, n)
		at := now.Add(-time.Duration(r.IntN(2100)) * time.Second)
		if seed%7 == 0 {
			at = now.Add(-LongStopCurrentWindow - time.Duration(r.IntN(3)-1)*time.Nanosecond)
		}
		place := pointOffsetNorthMetres(-235505200, -466333080, 0)
		for i := n - 1; i >= 0; i-- {
			switch {
			case r.IntN(90) == 0: // drives on
				place = pointOffsetNorthMetres(place.Lat, place.Lon, 150+float64(r.IntN(900)))
			case r.IntN(4) == 0: // moves about the yard
				place = pointOffsetNorthMetres(place.Lat, place.Lon, float64(r.IntN(121)-60))
			}
			fixes[i] = TrackFix{At: at, Lat: place.Lat, Lon: place.Lon, Accuracy: int32(r.IntN(54)), Coarse: r.IntN(20) == 0}
			at = at.Add(-step)
			if r.IntN(80) == 0 {
				at = at.Add(-time.Duration(r.IntN(120)) * time.Minute)
			}
		}
		threshold := MinLongStopSeconds + int64(r.IntN(9))*1800
		want, err := EvaluateLongStop("t", "s", "u", fixes, now, threshold)
		if err != nil {
			t.Fatal(err)
		}
		samples := make([]StopSample, n)
		for i, f := range fixes {
			samples[i] = StopSample{TrackFix: f, Seq: int32(i + 1), Ord: 1}
		}
		// The same rule as the read of the stored segments.
		start, last := n, -1
		for i := n - 1; i >= 0; i-- {
			if start = i; !samples[i].Precise() {
				continue
			}
			if last < 0 {
				last = i
			}
			if Metres(samples[i].point(), samples[last].point()) > float64(LongStopRadiusMetres) {
				break
			}
		}
		unread += start
		cut := r.IntN(n + 1)
		next, ok := RebuildStop(samples[:cut]).Advance(samples[cut:])
		if ok {
			resumed++
		} else {
			next = RebuildStop(samples)
		}
		for name, state := range map[string]StopCheckpoint{"tail": RebuildStop(samples[start:]), "checkpoint": next} {
			got, err := state.Alert("t", "s", "u", now, threshold)
			if err != nil || (got == nil) != (want == nil) || got != nil && *got != *want {
				t.Fatalf("seed %d: %s %+v, whole session %+v, %v", seed, name, got, want, err)
			}
		}
		if want != nil {
			raised++
		}
	}
	if raised < 150 || raised > 1350 || unread == 0 || resumed < 150 {
		t.Fatal("the generated sessions do not cover both answers", raised, unread, resumed)
	}
}
