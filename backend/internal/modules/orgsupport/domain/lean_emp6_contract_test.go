package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Connector.lean.
func TestLeanEmp6SupportScope(t *testing.T) {
	leancontract.Replay(t, "emp6/support-scope", func(c struct {
		Category string
		Minutes  int
	}) bool {
		return ValidScope(c.Category, c.Minutes)
	})
}
