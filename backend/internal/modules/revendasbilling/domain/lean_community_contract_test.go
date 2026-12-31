package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanCommunityRevendasAccess(t *testing.T) {
	type in struct {
		State               string
		Bound               bool
		Start               *int64
		Stop, Now, Refunded int64
	}
	type out struct {
		Active bool
		State  string
	}
	leancontract.Replay(t, "community/revendas-access", func(c in) out {
		var answers [2]out
		for i, cancelling := range []bool{false, true} {
			start := time.Time{}
			if c.Start != nil {
				start = time.Unix(*c.Start, 0)
			}
			stop := time.Unix(c.Stop, 0)
			s := Access(c.State, c.Bound, cancelling, start, stop, c.Refunded, time.Unix(c.Now, 0))
			if s.CanManage != c.Bound || s.Cancelling != (c.Bound && cancelling) || !s.Start.Equal(start) || !s.End.Equal(stop) {
				t.Errorf("%+v answers %+v", c, s)
			}
			answers[i] = out{Active: s.Active, State: s.State}
		}
		// A cancellation at the end of the term takes nothing from the paid time.
		if answers[0] != answers[1] {
			t.Errorf("%+v: a cancellation changed the access: %+v", c, answers)
		}
		return answers[0]
	})
}
