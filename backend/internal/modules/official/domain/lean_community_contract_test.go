package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The proof counts dates in days and moments in seconds since 1970.
func TestLeanCommunityNoticeWeek(t *testing.T) {
	type in struct {
		Latest   int64
		Recorded *int64
		Now      int64
	}
	week := func(end int64) Week {
		last := time.Unix(end*24*3600, 0).UTC()
		return Week{Start: last.AddDate(0, 0, -6), End: last}
	}
	leancontract.Replay(t, "community/notice-week", func(c in) string {
		var recorded *Week
		if c.Recorded != nil {
			last := week(*c.Recorded)
			recorded = &last
		}
		return DecideWeekNotice(week(c.Latest), recorded, time.Unix(c.Now, 0).UTC()).String()
	})
}
