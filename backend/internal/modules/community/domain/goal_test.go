package domain

import "testing"

func TestWeeklyGoal_COIN21(t *testing.T) {
	for active, want := range map[int]int{0: 0, 1: 1, 4: 4, 5: 5, 6: 5, 20: 5, 21: 6, 24: 6, 25: 7, 40: 10, 1538: 385} {
		if got := WeeklyGoal(active); got != want {
			t.Errorf("%d active stations: goal %d, want %d", active, got, want)
		}
	}
}
