package orgapi

import (
	"encoding/json"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Pilot.lean.
func TestLeanEmp6PilotBody(t *testing.T) {
	leancontract.Replay(t, "emp6/pilot-body", func(body json.RawMessage) bool { return PilotBodyOK(body) })
}
