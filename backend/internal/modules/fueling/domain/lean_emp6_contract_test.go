package domain

import (
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Fueling.lean.
func TestLeanEmp6FuelingSimilar(t *testing.T) {
	type supply struct {
		Asset, Day     int
		Minute         *int
		Product        ProductCode
		Quantity, Paid int64
	}
	type in struct {
		One, Other supply
		Window     int64
	}
	read := func(s supply) Supply {
		clock := ""
		if s.Minute != nil {
			clock = fmt.Sprintf("%02d:%02d", *s.Minute/60, *s.Minute%60)
		}
		at, err := NewMoment(fmt.Sprintf("2026-03-%02d", s.Day), clock)
		if err != nil {
			t.Fatal(err)
		}
		return Supply{AssetID: fmt.Sprint(s.Asset), Product: s.Product, At: at, Quantity: s.Quantity, Paid: s.Paid}
	}
	leancontract.Replay(t, "emp6/fueling-similar", func(c in) bool {
		one, other := read(c.One), read(c.Other)
		if one.Similar(other, c.Window) != other.Similar(one, c.Window) {
			t.Errorf("only one of the two shows the other: %+v", c)
		}
		return one.Similar(other, c.Window)
	})
}
