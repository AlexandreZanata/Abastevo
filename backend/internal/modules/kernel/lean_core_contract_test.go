package kernel

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractParsePrice(t *testing.T) {
	type in struct {
		Product Product
		Unit    Unit
		Text    string
	}
	type out struct {
		Milli   int64
		Refused string
	}
	leancontract.Replay(t, "core/parse-price", func(c in) out {
		price, err := ParsePrice(c.Product, c.Unit, c.Text)
		if err != nil {
			return out{Refused: QuarantineCode(err)}
		}
		if price.Raw != c.Text {
			t.Errorf("%q: the source text became %q", c.Text, price.Raw)
		}
		return out{Milli: price.Milli}
	})
}

func TestLeanContractPublicName(t *testing.T) {
	type in struct{ Name, CNPJ string }
	type out struct {
		CPF           bool
		Public, Legal string
	}
	leancontract.Replay(t, "core/public-name", func(c in) out {
		return out{
			CPF:    HasCPFShapedToken(c.Name),
			Public: PublicStationName(c.Name, c.CNPJ), Legal: PublicStationLegalName(c.Name),
		}
	})
}
