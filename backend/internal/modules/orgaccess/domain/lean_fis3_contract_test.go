package domain_test

import (
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-FIS-250. The roles behind each right over a fiscal document.
func TestLeanContractFiscalDocumentRights(t *testing.T) {
	type out struct {
		Roles     []d.Role
		Delegable bool
	}
	catalog := d.SystemCatalog()
	if len(catalog.Roles()) != len(leanRoles()) {
		t.Fatal("the contract knows another number of roles")
	}
	leancontract.Replay(t, "fis3/document-rights", func(right d.Permission) out {
		got := out{Roles: []d.Role{}, Delegable: d.Delegable(right)}
		for _, role := range leanRoles() {
			rule, err := catalog.Lookup(role, right)
			if err != nil {
				t.Fatal(role, right, err)
			}
			if rule.Coverage() != d.Denied {
				got.Roles = append(got.Roles, role)
			}
		}
		return got
	})
}
