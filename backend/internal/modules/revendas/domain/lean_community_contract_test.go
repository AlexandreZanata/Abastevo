package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanCommunityRevendasName(t *testing.T) {
	type in struct {
		Name  string
		Brand bool
	}
	leancontract.Replay(t, "community/revendas-name", func(c in) bool {
		fine := Vehicle{Name: "A", Fuel: "etanol", Price: 430, Efficiency: 800}
		draft := Draft{Brand: "Loja Um", Consent: true, Comparison: Comparison{KM: 1000, Years: 3, A: fine, B: fine}}
		if c.Brand {
			draft.Brand = c.Name
			return draft.Valid()
		}
		first, second := draft, draft
		first.Comparison.A.Name, second.Comparison.B.Name = c.Name, c.Name
		if first.Valid() != second.Valid() {
			t.Errorf("%q: the two vehicles differ", c.Name)
		}
		return first.Valid()
	})
}

func TestLeanCommunityRevendasDraft(t *testing.T) {
	leancontract.Replay(t, "community/revendas-draft", func(d Draft) bool { return d.Valid() })
}
