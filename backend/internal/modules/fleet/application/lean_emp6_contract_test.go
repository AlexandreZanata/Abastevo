package application_test

import (
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Fleet.lean. Instants are microseconds.
func TestLeanEmp6FleetTransfer(t *testing.T) {
	type in struct {
		Effective, Now int64
		Withdrawn      *int64
	}
	at := func(n int64) time.Time {
		return time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Microsecond)
	}
	leancontract.Replay(t, "emp6/fleet-transfer", func(c in) app.TransferState {
		view := app.TransferView{EffectiveAt: at(c.Effective)}
		if c.Withdrawn != nil {
			withdrawn := at(*c.Withdrawn)
			view.CancelledAt = &withdrawn
		}
		return view.StateAt(at(c.Now))
	})
}
