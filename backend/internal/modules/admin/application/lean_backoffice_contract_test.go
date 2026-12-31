package application

import (
	"testing"
	"time"

	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-ADM-14: contracts/lean/Abastevo/Rules/BackofficeData.lean. Times are seconds from now.
func TestLeanBackofficeGrantWindow(t *testing.T) {
	type in struct {
		Tier entdomain.Tier
		Days *int
		Ends *int64 `json:"ends_in"`
	}
	type out struct {
		Accepted bool
		Ends     *int64 `json:"ends_in"`
	}
	now := time.Unix(1_000_000_000, 0)
	leancontract.Replay(t, "backoffice/grant-window", func(c in) out {
		var end *time.Time
		if c.Ends != nil {
			at := now.Add(time.Duration(*c.Ends) * time.Second)
			end = &at
		}
		stored, err := grantWindow(now, c.Tier, c.Days, end)
		if err != nil {
			return out{}
		}
		if stored == nil {
			return out{Accepted: true}
		}
		seconds := int64(stored.Sub(now) / time.Second)
		return out{true, &seconds}
	})
}
