package domain

import (
	"hash/maphash"
	"math"
	"strconv"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func TestWindowForgetsWhatItsSpanNoLongerCovers(t *testing.T) {
	var w window
	w.add(noon, time.Minute, 100)
	for _, step := range []struct {
		after time.Duration
		want  int
	}{{0, 100}, {30 * time.Second, 100}, {time.Minute, 100}, {90 * time.Second, 50}, {2 * time.Minute, 0}} {
		probe := w
		if got := probe.total(noon.Add(step.after), time.Minute); got != step.want {
			t.Errorf("after %s: %d, want %d", step.after, got, step.want)
		}
	}
}

func TestWindowSurvivesAClockThatGoesBack(t *testing.T) {
	var w window
	w.add(noon, time.Minute, 100)
	if got := w.total(noon.Add(-time.Hour), time.Minute); got != 0 {
		t.Fatalf("an older clock kept %d events", got)
	}
	w.add(noon.Add(-time.Hour), time.Minute, 3)
	if got := w.total(noon.Add(-time.Hour), time.Minute); got != 3 {
		t.Fatalf("got %d, want 3", got)
	}
}

// One estimate with 128 registers has a standard error of 9 %, and about one in
// a thousand is more than 35 % too high. So the limits are for the average and
// the spread of many estimates, each with its own seed: a wrong formula, rank or
// register moves them, and chance does not.
func TestSketchCountsDifferentValues(t *testing.T) {
	const sketches = 200
	for _, different := range []int{0, 1, 10, 100, 800, 5000} {
		sum, squares := 0.0, 0.0
		for range sketches {
			seed := maphash.MakeSeed()
			var s sketch
			for range 2 { // repeats do not count
				for i := range different {
					s.add(noon, time.Hour, maphash.String(seed, "station-"+strconv.Itoa(i)))
				}
			}
			got := s.total(noon, time.Hour)
			off := float64(got-different) / float64(max(different, 1))
			sum += off
			squares += off * off
			if half := s.total(noon.Add(90*time.Minute), time.Hour); half < got*2/5 || half > got*3/5+1 {
				t.Errorf("half an hour into the next hour %d of %d are left", half, got)
			}
			if got := s.total(noon.Add(2*time.Hour), time.Hour); got != 0 {
				t.Errorf("two hours later %d are left", got)
			}
		}
		if bias, spread := sum/sketches, math.Sqrt(squares/sketches); math.Abs(bias) > 0.05 || spread > 0.14 {
			t.Errorf("%d different values: %+.1f %% on average, with an error of %.1f %%", different, 100*bias, 100*spread)
		}
	}
}
