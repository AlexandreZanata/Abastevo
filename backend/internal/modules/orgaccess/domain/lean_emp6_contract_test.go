package domain_test

import (
	"slices"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Panel.lean: the hints are compared whole and in order.
func TestLeanEmp6PanelCommands(t *testing.T) {
	type in struct {
		Fresh  bool
		Now    int64
		Grants []leanGrant
	}
	scope := assignmentScope(t, leanCompany(1))
	leancontract.Replay(t, "emp6/panel-commands", func(c in) []d.Permission {
		grants := make([]d.Assignment, 0, len(c.Grants))
		for i, g := range c.Grants {
			grants = append(grants, g.assignment(t, i))
		}
		shown, _, err := d.ContextHints(scope, leanID(1), grants, leanTime(c.Now), c.Fresh)
		if err != nil {
			t.Fatal(err)
		}
		return shown
	})
}

// The roles that the panel offers to give come only from the member who asks: the owner role of somebody else in the
// same list opens nothing.
func TestContextHintsNeverOfferTheRolesOfAnotherMember(t *testing.T) {
	scope := assignmentScope(t, leanCompany(1))
	owner := d.ContextGrant{Role: d.Owner, Scope: d.OrgScope}
	offered := func(second int) []d.ContextGrant {
		grants := []d.Assignment{
			leanGrant{Company: 1, Member: 1, Role: d.Admin, Scope: d.OrgScope, Since: 1}.assignment(t, 0),
			leanGrant{Company: 1, Member: second, Role: d.Owner, Scope: d.OrgScope, Since: 1}.assignment(t, 1),
		}
		_, given, err := d.ContextHints(scope, leanID(1), grants, leanTime(10), true)
		if err != nil {
			t.Fatal(err)
		}
		return given
	}
	if !slices.Contains(offered(1), owner) {
		t.Fatal("the owner is not offered the own role")
	}
	if given := offered(2); len(given) == 0 || slices.Contains(given, owner) {
		t.Fatal("the role of another member is offered", given)
	}
}
