package domain_test

import (
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"testing"
)

func TestFiscalMatrix(t *testing.T) {
	for _, role := range d.SystemCatalog().Roles() {
		want := d.Denied
		switch role.Key {
		case d.Owner, d.Admin, d.Finance:
			want = d.AssignedScope
		}
		require(t, role.Key, "fiscal.ledger.manage", want)
	}
	if _, err := d.SystemCatalog().Lookup(d.Owner, "fiscal.document.issue"); err != d.ErrUnknownPermission {
		t.Fatal("issuance leaked into workspace")
	}
}
