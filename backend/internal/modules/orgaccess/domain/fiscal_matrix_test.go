package domain_test

import (
	"slices"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// B-BR-FIS-250. Each step of a document has its own key. The beta grants
// issuing and cancelling to nobody.
func TestFiscalMatrix(t *testing.T) {
	finance := []d.Role{d.Owner, d.Admin, d.Finance}
	managers := []d.Role{d.Owner, d.Admin}
	granted := map[d.Permission][]d.Role{
		"fiscal.ledger.manage":    finance,
		"fiscal.ledger.read":      finance,
		"fiscal.document.read":    finance,
		"fiscal.document.prepare": finance,
		"fiscal.document.approve": managers,
		"fiscal.document.export":  managers,
		"fiscal.document.issue":   nil,
		"fiscal.document.cancel":  nil,
	}
	catalog := d.SystemCatalog()
	for permission, roles := range granted {
		if d.Delegable(permission) {
			t.Fatal("a fiscal right passed by delegation", permission)
		}
		for _, role := range catalog.Roles() {
			want := d.Denied
			if slices.Contains(roles, role.Key) {
				want = d.AssignedScope
			}
			require(t, role.Key, permission, want)
		}
	}
	unassigned := catalog.UnassignedPermissions()
	for _, permission := range []d.Permission{"fiscal.document.issue", "fiscal.document.cancel"} {
		if !slices.Contains(unassigned, permission) {
			t.Fatal("a role may issue or cancel", permission)
		}
	}
}
