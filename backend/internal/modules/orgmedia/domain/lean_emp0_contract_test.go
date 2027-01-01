package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp0Values.lean. No answer is a refusal.
func TestLeanEmp0PrivatePlace(t *testing.T) {
	type in struct {
		Company, Document, SHA256, Type, Scope string
		Bytes, Revision                        int64
		Synthetic                              bool
	}
	leancontract.Replay(t, "emp0/private-place", func(c in) string {
		id, err := kernel.ParseOrgID(c.Scope)
		if err != nil {
			t.Fatal(err)
		}
		scope, err := kernel.NewOrgScope(id)
		if err != nil {
			t.Fatal(err)
		}
		place, err := Object{OrgID: c.Company, DocumentID: c.Document, SHA256: c.SHA256, MIME: c.Type, Bytes: c.Bytes,
			Revision:  c.Revision,
			Synthetic: c.Synthetic}.Key(scope)
		if (err == nil) != (place != "") {
			t.Errorf("%+v: %q, %v", c, place, err)
		}
		return place
	})
}
