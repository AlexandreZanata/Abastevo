package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/AccessGate.lean: times are seconds.
func TestLeanAccessFresh(t *testing.T) {
	type in struct{ SignedInAt, Now int64 }
	leancontract.Replay(t, "access/fresh", func(c in) bool {
		var signedIn time.Time
		if c.SignedInAt != 0 {
			signedIn = time.Unix(c.SignedInAt, 0)
		}
		return Fresh(signedIn, time.Unix(c.Now, 0))
	})
}
