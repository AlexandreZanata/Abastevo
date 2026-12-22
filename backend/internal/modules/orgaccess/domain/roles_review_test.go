package domain_test

import (
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"testing"
)

func TestRoleGrantCannotInventFinancialAuthority(t *testing.T) {
	c := d.SystemCatalog()
	if d.CanAssignRole(c, []d.Role{d.Admin}, d.Finance) {
		t.Fatal("ADMIN lacking fin.payment.record granted FINANCE")
	}
	if !d.CanAssignRole(c, []d.Role{d.Admin, d.Finance}, d.Finance) {
		t.Fatal("effective role union not honored")
	}
}

// B-BR-EMP-740: every company role must have somebody who can give it, and an
// administrator still gives neither ownership nor financial authority.
func TestEveryCompanyRoleCanBeGranted(t *testing.T) {
	c := d.SystemCatalog()
	company := []d.Role{d.Admin, d.FleetManager, d.Supervisor, d.Finance, d.Approver, d.Driver, d.OperationsStaff, d.Auditor}
	for _, scope := range []d.ScopeType{d.OrgScope, d.UnitScope, d.CostCentreScope, d.TeamScope, d.AssetScope, d.SelfScope} {
		for _, role := range company {
			if !d.CanAssignScopedRole(c, []d.Role{d.Owner}, role, scope) {
				t.Error("nobody can grant", role, scope)
			}
			if got, want := d.CanAssignScopedRole(c, []d.Role{d.Admin}, role, scope), role != d.Finance; got != want {
				t.Error("ADMIN grants", role, scope, got)
			}
		}
		if d.CanAssignScopedRole(c, []d.Role{d.Admin}, d.Owner, scope) {
			t.Error("ADMIN grants ownership", scope)
		}
	}
}

func TestRoleGrantPreservesCoverageAndSourceGaps(t *testing.T) {
	c := d.SystemCatalog()
	// Only the two entry keys may widen; any other own-records descriptor of
	// the grantor keeps refusing the wider one.
	for _, role := range []d.Role{d.Driver, d.OperationsStaff} {
		if d.PermissionsWithin(c, []d.Role{role}, d.Auditor, false) || d.PermissionsWithin(c, []d.Role{role}, d.Approver, false) {
			t.Fatal("own records became the records of others", role)
		}
	}
	if d.CanAssignScopedRole(c, []d.Role{d.Admin}, d.Finance, d.SelfScope) {
		t.Fatal("SELF narrowed coverage but invented missing financial permission")
	}
	if !d.PermissionsWithin(c, []d.Role{d.Finance}, d.Finance, true) {
		t.Fatal("self-reduction wrongly requires grant authority on the assignment reduced")
	}
	if d.PermissionsWithin(c, []d.Role{d.Driver}, d.Supervisor, true) {
		t.Fatal("role restrictions or missing permission removed")
	}
	// AUTH-006 admits UNIT/COST_CENTRE/TEAM/ASSET (structural_test.go); an
	// unknown or station scope is still never grantable here.
	if d.CanAssignScopedRole(c, []d.Role{d.Owner}, d.Admin, "STATION") {
		t.Fatal("unavailable station scope silently admitted")
	}
}
