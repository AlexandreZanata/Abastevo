package application

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp7Approval.lean.
func TestLeanContractEmp7ApprovalLimits(t *testing.T) {
	leancontract.Replay(t, "emp7/approval-limits", func(c ApprovalLimits) bool { return c.Validate() == nil })
}
