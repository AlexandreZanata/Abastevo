package domain

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanGarage is the number of vehicles that the account holds and whether it
// has the capability of more than one.
type leanGarage struct {
	held     int64
	multiple bool
}

func (g *leanGarage) UnmarshalJSON(raw []byte) error {
	return json.Unmarshal(raw, &[2]any{&g.held, &g.multiple})
}

func TestLeanContractVehicleRegistration(t *testing.T) {
	leancontract.Replay(t, "coins/vehicle-registration", func(c leanGarage) string {
		err := RequireVehicleRegistration(c.held, c.multiple)
		switch {
		case err == nil:
			return "ok"
		case errors.Is(err, ErrInvalid):
			return "invalid"
		case errors.Is(err, ErrQuota):
			return "quota"
		case errors.Is(err, ErrDenied):
			return "denied"
		default:
			return err.Error()
		}
	})
}
