package application

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractIdempotency(t *testing.T) {
	type in struct{ Found, Completed, Expired, Same bool }
	names := map[Action]string{
		ActionExecute: "execute", ActionReplay: "replay", ActionConflict: "conflict", ActionReserve: "reserve",
	}
	leancontract.Replay(t, "core/idempotency", func(c in) string {
		return names[Decide(c.Found, c.Completed, c.Expired, c.Same)]
	})
}
