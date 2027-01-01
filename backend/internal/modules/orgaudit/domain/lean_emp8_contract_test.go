package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp8Trail.lean.
func TestLeanEmp8EntryOrigin(t *testing.T) {
	type in struct{ Action, Reason string }
	leancontract.Replay(t, "emp8/entry-origin", func(c in) Origin { return OriginOf(c.Action, c.Reason) })
}
