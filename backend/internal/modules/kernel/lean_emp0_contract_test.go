package kernel

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp0Values.lean. No answer is a refusal.
func TestLeanEmp0OrganizationID(t *testing.T) {
	leancontract.Replay(t, "emp0/organization-id", func(raw string) string {
		id, err := ParseOrgID(raw)
		scope, scopeErr := NewOrgScope(id)
		if (err == nil) != (scopeErr == nil) || (err == nil) != (scope.Validate() == nil) {
			t.Errorf("%q: the identifier and the scope do not agree: %v, %v", raw, err, scopeErr)
		}
		if scope.OrgID().String() != id.String() {
			t.Errorf("%q: the scope is of %q", raw, scope.OrgID().String())
		}
		return id.String()
	})
}
