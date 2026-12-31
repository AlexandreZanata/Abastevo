package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractStock(t *testing.T) {
	type tank struct{ Quantity, Value int64 }
	type in struct {
		Tank      tank
		Overdraft bool
		Moves     []struct {
			Kind           string
			Quantity, Paid int64
		}
	}
	type out struct {
		Tank             tank
		Bought, Consumed int64
	}
	leancontract.Replay(t, "core/stock", func(c in) out {
		pool := Pool{
			Product: "DIESEL_S10", Unit: "L", QuantityMilli: c.Tank.Quantity, ValueCentavos: c.Tank.Value,
			AllowNegative: c.Overdraft,
		}
		var answer out
		for _, m := range c.Moves {
			var next Pool
			var moved ValuationOutcome
			var err error
			if m.Kind == "buy" {
				next, moved, err = pool.Receive("DIESEL_S10", m.Quantity, m.Paid)
			} else {
				next, moved, err = pool.Dispense("DIESEL_S10", m.Quantity)
			}
			if err != nil {
				if next != pool || moved != (ValuationOutcome{}) {
					t.Errorf("%+v: a refused move changed the tank", c)
				}
				continue
			}
			if moved.AfterQuantityMilli != next.QuantityMilli || moved.AfterValueCentavos != next.ValueCentavos {
				t.Errorf("%+v: the movement says %+v and the tank is %+v", c, moved, next)
			}
			if m.Kind == "buy" {
				answer.Bought += moved.MovedCentavos
			}
			answer.Consumed += moved.RecognizedExpenseCentavos
			pool = next
		}
		answer.Tank = tank{pool.QuantityMilli, pool.ValueCentavos}
		return answer
	})
}
