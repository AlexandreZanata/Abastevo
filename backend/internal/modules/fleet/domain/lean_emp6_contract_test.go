package domain_test

import (
	"strings"
	"testing"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Fleet.lean.
func TestLeanEmp6Supplier(t *testing.T) {
	type in struct {
		Kinds                     []fleet.SupplierKind
		Name                      string
		LegalName                 string `json:"legal_name"`
		State, Declared, Document string
		Station                   bool
	}
	type out struct {
		Kinds        []fleet.SupplierKind
		DocumentKind string `json:"document_kind"`
		Document     string
	}
	words := func(class string, limit int) string {
		return map[string]string{"EMPTY": "", "BLANK": "  ", "SAID": " Synthetic ", "FULL": strings.Repeat("ç", limit),
			"LONG": strings.Repeat("a", limit+1), "TWO_LINES": "a\nb"}[class]
	}
	leancontract.Replay(t, "emp6/supplier", func(c in) *out {
		v := fleet.Supplier{Kinds: c.Kinds, Name: words(c.Name, 120), LegalName: words(c.LegalName, 160),
			State:        c.State,
			DocumentKind: c.Declared, Document: c.Document}
		if c.Station {
			v.StationID = "7b0e2a54-0000-4000-8000-000000000821"
		}
		got, err := fleet.NewSupplier(v)
		if err != nil {
			return nil
		}
		if got.Name != strings.TrimSpace(v.Name) || got.LegalName != strings.TrimSpace(v.LegalName) ||
			got.StationID != v.StationID || got.State != v.State {
			t.Errorf("the stored supplier is not the stated one: %+v", got)
		}
		return &out{Kinds: got.Kinds, DocumentKind: got.DocumentKind, Document: got.Document}
	})
}
