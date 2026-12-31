package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractCommission(t *testing.T) {
	// The paid centavos, the refunded ones and the rate; null is a refusal.
	leancontract.Replay(t, "coins/pauta-commission", func(c [3]int64) *int64 {
		commission, err := Commission(c[0], c[1], int32(c[2]))
		if err != nil {
			return nil
		}
		return &commission
	})
}

func TestLeanContractPartnerCode(t *testing.T) {
	leancontract.Replay(t, "coins/pauta-partner-code", func(raw string) *string {
		code, err := Code(raw)
		if err != nil {
			return nil
		}
		return &code
	})
}
