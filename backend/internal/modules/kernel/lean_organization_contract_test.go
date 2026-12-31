package kernel_test

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/OrganizationStructure.lean.
func TestLeanOrganizationCNPJ(t *testing.T) {
	type out struct {
		Stored  string
		Letters bool
	}
	leancontract.Replay(t, "organization/cnpj", func(c struct{ Text string }) *out {
		number, err := kernel.ParseCNPJ(c.Text)
		if err != nil {
			if !errors.Is(err, kernel.ErrInvalidCNPJ) || number != (kernel.CNPJ{}) {
				t.Fatal("a refusal with another reason or with a number", err)
			}
			return nil
		}
		return &out{number.Normalized(), number.Alphanumeric()}
	})
}
