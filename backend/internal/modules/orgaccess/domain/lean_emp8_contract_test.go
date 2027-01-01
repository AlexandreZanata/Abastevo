package domain_test

import (
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp8Trail.lean, over the decision of Access.lean.

// What people with several roles hold over the company itself, and who of them has the three rights of the
// complete export. Only roles of their own count for a file.
func TestLeanEmp8CompanyRights(t *testing.T) {
	type in struct {
		Asked  []d.Permission
		Now    int64
		Grants []leanGrant
	}
	type out struct {
		Held     []d.Permission
		Complete bool
	}
	scope := assignmentScope(t, leanCompany(1))
	company := d.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	leancontract.Replay(t, "emp8/company-rights", func(c in) out {
		own := d.OwnAssignments(leanAssignments(t, c.Grants))
		got := out{Held: []d.Permission{}, Complete: true}
		for _, key := range c.Asked {
			if leanCovered(t, own, key, company, c.Now) {
				got.Held = append(got.Held, key)
			}
		}
		for _, key := range []d.Permission{"rpt.export.run", "audit.event.read", "org.settings.manage"} {
			got.Complete = got.Complete && leanCovered(t, own, key, company, c.Now)
		}
		return got
	})
}
