package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-CRASH-02. The model is in contracts/lean/Abastevo/Rules/DefenseCrash.lean.
func TestLeanDefenseCrashReport(t *testing.T) {
	leancontract.Replay(t, "defense/crash-report", func(c Crash) bool { return c.Valid() })
}
