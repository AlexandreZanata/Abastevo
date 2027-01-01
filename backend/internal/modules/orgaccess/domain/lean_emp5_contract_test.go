package domain_test

import (
	"slices"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp5Content.lean; people and
// grants are read as in lean_access_contract_test.go.
func TestLeanEmp5DocumentContent(t *testing.T) {
	type in struct {
		Fresh  bool
		Now    int64
		Grants []leanGrant
	}
	scope := assignmentScope(t, leanCompany(1))
	leancontract.Replay(t, "emp5/document-content", func(c in) bool {
		assignments := make([]d.Assignment, 0, len(c.Grants))
		for i, g := range c.Grants {
			assignments = append(assignments, g.assignment(t, i))
		}
		permissions, _, err := d.ContextHints(scope, leanID(1), assignments, leanTime(c.Now), c.Fresh)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		return slices.Contains(permissions, "doc.document.view_content")
	})
}
