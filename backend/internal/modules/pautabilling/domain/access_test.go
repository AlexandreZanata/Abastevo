package domain

import (
	"testing"
	"time"
)

func TestAccessRequiresPaidTermAndHandlesExitAndRefund(t *testing.T) {
	now := time.Unix(300, 0)
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	for _, tc := range []struct {
		state    string
		at       time.Time
		refunded int64
		active   bool
	}{
		{"pending", now, 0, false},
		{"processing", now, 0, false},
		{"active", start, 0, true},
		{"active", end, 0, false},
		{"active", start.Add(-time.Second), 0, false},
		{"past_due", now, 0, true},
		{"cancelled", now, 0, true},
		{"cancelled", end, 0, false},
		{"active", now, 1, true},
		{"active", now, Price, false},
		{"other", now, 0, false},
	} {
		got := Access(tc.state, true, false, start, end, tc.refunded, tc.at)
		if got.Active != tc.active {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
	if Access("active", false, false, start, end, 0, now).Active {
		t.Fatal("no subscription")
	}
	if Access("active", true, false, time.Time{}, time.Time{}, 0, now).Active {
		t.Fatal("no invoice")
	}
}
