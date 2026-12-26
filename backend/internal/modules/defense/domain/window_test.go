package domain

import (
	"hash/maphash"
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

func TestSketchCountsDifferentValues(t *testing.T) {
	seed := maphash.MakeSeed()
	for _, different := range []int{0, 1, 10, 100, 800, 5000} {
		var s sketch
		for range 3 { // repeats do not count
			for i := range different {
				s.add(noon, time.Hour, maphash.String(seed, "station-"+strconv.Itoa(i)))
			}
		}
		got := s.total(noon, time.Hour)
		if low, high := different*65/100, different*135/100+1; got < low || got > high {
			t.Errorf("%d different values counted as %d", different, got)
		}
		if half := s.total(noon.Add(90*time.Minute), time.Hour); half < got*2/5 || half > got*3/5+1 {
			t.Errorf("half an hour into the next hour %d of %d are left", half, got)
		}
		if got := s.total(noon.Add(2*time.Hour), time.Hour); got != 0 {
			t.Errorf("two hours later %d are left", got)
		}
	}
}
