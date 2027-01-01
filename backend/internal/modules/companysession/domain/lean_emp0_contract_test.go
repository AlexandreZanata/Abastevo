package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp0Values.lean: times are seconds, and zero is no time.
func TestLeanEmp0CompanySession(t *testing.T) {
	type in struct{ Created, Seen, Expires, Now int64 }
	instant := func(seconds int64) time.Time {
		if seconds == 0 {
			return time.Time{}
		}
		return time.Unix(seconds, 0)
	}
	leancontract.Replay(t, "emp0/company-session", func(c in) bool {
		return Live(instant(c.Created), instant(c.Seen), instant(c.Expires), instant(c.Now))
	})
}
