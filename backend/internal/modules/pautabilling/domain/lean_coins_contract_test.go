package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractPautaAccess(t *testing.T) {
	type in struct {
		State               string
		Bound, Cancelling   bool
		Start               *int64
		Stop, Refunded, Now int64
	}
	type out struct {
		Active bool
		State  string
	}
	at := func(seconds int64) time.Time { return time.Unix(1_800_000_000+seconds, 0) }
	leancontract.Replay(t, "coins/pauta-access", func(c in) out {
		var start time.Time
		if c.Start != nil {
			start = at(*c.Start)
		}
		status := Access(c.State, c.Bound, c.Cancelling, start, at(c.Stop), c.Refunded, at(c.Now))
		if status.CanManage != c.Bound || status.Cancelling != (c.Bound && c.Cancelling) {
			t.Errorf("%+v: %+v", c, status)
		}
		return out{status.Active, status.State}
	})
}
