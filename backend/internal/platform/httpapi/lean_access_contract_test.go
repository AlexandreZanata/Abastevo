package httpapi

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/AccessApi.lean: it numbers the
// filters, zero is a cursor without any, and times are seconds.
func TestLeanAccessAPICursor(t *testing.T) {
	type in struct {
		Made, Asked int
		At, Now     int64
		Genuine     bool
	}
	filters := []string{"", FilterHash("prices", "PR"), FilterHash("prices", "SP")}
	leancontract.Replay(t, "access/api-cursor", func(c in) bool {
		secret, other := []byte("synthetic secret of the test, one"), []byte("synthetic secret of the test, two")
		signed := secret
		if !c.Genuine {
			signed = other
		}
		last, err := Open(secret, Seal(signed, filters[c.Made], "last row", time.Unix(c.At, 0)), filters[c.Asked], time.Unix(c.Now, 0))
		if err == nil && last != "last row" {
			t.Errorf("%+v: the place of the next page changed: %q", c, last)
		}
		return err == nil
	})
}
