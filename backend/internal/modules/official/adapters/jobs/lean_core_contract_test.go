package jobs

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractFloatNoise(t *testing.T) {
	type in struct{ Text string }
	type out struct {
		Milli   int64
		Refused string
	}
	leancontract.Replay(t, "core/float-noise", func(c in) out {
		exact, ok := admitFloatNoise(c.Text)
		if !ok {
			return out{Refused: "over-precision"}
		}
		price, err := kernel.ParsePrice(kernel.Ethanol, kernel.Liter, exact)
		if err != nil {
			t.Errorf("%s: the admitted text %q is no price: %v", c.Text, exact, err)
		}
		return out{Milli: price.Milli}
	})
}
