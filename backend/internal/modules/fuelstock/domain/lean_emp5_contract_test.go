package domain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanTank struct {
	Product, Unit   int
	Quantity, Value int64
	Overdraft       bool
}

func leanStockName(kind string, n int) string {
	if n == 0 {
		return " "
	}
	return fmt.Sprintf("%s_%d", kind, n)
}

func (l leanTank) pool() Pool {
	return Pool{Product: leanStockName("PRODUCT", l.Product), Unit: leanStockName("UNIT", l.Unit),
		QuantityMilli: l.Quantity,
		ValueCentavos: l.Value, AllowNegative: l.Overdraft}
}

// The model is contracts/lean/Abastevo/Rules/Emp5Stock.lean: two tanks and the commands that arrive one after another.
func TestLeanEmp5StockYard(t *testing.T) {
	type command struct {
		Kind           string
		Second         bool
		Product        int
		Quantity, Paid int64
		Reasoned       bool
	}
	type in struct {
		A, B     leanTank
		Commands []command
	}
	type out struct {
		A, B                       leanTank
		Paid, Consumed, WrittenOff int64
		Refusals                   []string
	}
	refusals := map[error]string{ErrInvalidInput: "INVALID", ErrNegativeQuantityError: "QUANTITY",
		ErrInsufficientStock: "INSUFFICIENT", ErrProductMismatch: "PRODUCT"}
	leancontract.Replay(t, "emp5/stock-yard", func(c in) out {
		pools := [2]Pool{c.A.pool(), c.B.pool()}
		answer := out{Refusals: []string{}}
		for _, command := range c.Commands {
			own := 0
			if command.Second {
				own = 1
			}
			before, product := pools, leanStockName("PRODUCT", command.Product)
			var moved ValuationOutcome
			var err error
			switch command.Kind {
			case "RECEIPT":
				pools[own], moved, err = pools[own].Receive(product, command.Quantity, command.Paid)
				answer.Paid += moved.MovedCentavos
			case "DISPENSE":
				pools[own], moved, err = pools[own].Dispense(product, command.Quantity)
			case "TRANSFER":
				pools[own], pools[1-own], moved, err = Transfer(pools[own], pools[1-own], product, command.Quantity)
			case "ADJUST":
				reason := "  "
				if command.Reasoned {
					reason = "Measured with the ruler"
				}
				pools[own], moved, err = pools[own].Adjust(command.Quantity, reason)
				answer.WrittenOff += moved.MovedCentavos
			}
			answer.Consumed += moved.RecognizedExpenseCentavos
			if err != nil {
				for known, code := range refusals {
					if errors.Is(err, known) {
						answer.Refusals = append(answer.Refusals, code)
					}
				}
				if pools != before || moved != (ValuationOutcome{}) {
					t.Errorf("%+v: a refused command changed the tanks", command)
				}
				continue
			}
			if moved.AfterQuantityMilli != pools[own].QuantityMilli || moved.AfterValueCentavos != pools[own].ValueCentavos {
				t.Errorf("%+v: the movement says %+v and the tank is %+v", command, moved, pools[own])
			}
		}
		back := func(l leanTank, p Pool) leanTank {
			l.Quantity, l.Value = p.QuantityMilli, p.ValueCentavos
			return l
		}
		answer.A, answer.B = back(c.A, pools[0]), back(c.B, pools[1])
		return answer
	})
}
