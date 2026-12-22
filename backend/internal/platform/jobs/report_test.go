package jobs

import (
	"testing"
	"time"
)

// Five schedules run every minute. Their success says nothing; a slow one does.
func TestQuickScheduledSuccessIsNotWorthALine(t *testing.T) {
	scheduled, business := Job{DedupeKey: "schedule:sweep:2026"}, Job{DedupeKey: "verify:1"}
	for name, tc := range map[string]struct {
		job    Job
		result string
		took   time.Duration
		want   bool
	}{
		"quick schedule":        {scheduled, resultDone, 29 * time.Second, false},
		"slow schedule":         {scheduled, resultDone, 30 * time.Second, true},
		"quick failed schedule": {scheduled, resultRetry, time.Second, true},
		"dead schedule":         {scheduled, resultDead, time.Second, true},
		"quick business job":    {business, resultDone, time.Millisecond, true},
	} {
		if got := worthALine(tc.job, tc.result, tc.took); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
