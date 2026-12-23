package domain

import "testing"

func TestSmallDifferencesAreNotCalledOne(t *testing.T) {
	// Half a percent of R$ 6.000 is three cents.
	for deviation, want := range map[int64]Position{-250: Below, -30: Below, -29: Equal, 0: Equal, 29: Equal, 30: Above, 400: Above} {
		if got := PositionOf(deviation, 6000); got != want {
			t.Errorf("PositionOf(%d) = %s, want %s", deviation, got, want)
		}
	}
	for change, want := range map[int64]Direction{-31: Falling, -10: Steady, 10: Steady, 31: Rising} {
		if got := DirectionOf(change, 6000); got != want {
			t.Errorf("DirectionOf(%d) = %s, want %s", change, got, want)
		}
	}
}

func TestEveryWindowCanBeReached(t *testing.T) {
	last := 0
	for _, w := range ComparisonWindows {
		if w.Weeks <= last || w.MinWeeks < 2 || w.MinWeeks > w.Weeks {
			t.Errorf("window %+v after %d weeks", w, last)
		}
		last = w.Weeks
	}
}
