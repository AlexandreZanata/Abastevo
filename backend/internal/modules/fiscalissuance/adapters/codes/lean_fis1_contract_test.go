package codes

import (
	"fmt"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// The contract runs over a synthetic table, so the original one can change.
func TestLeanContractFis1Search(t *testing.T) {
	type in struct {
		Size  int
		Query string
	}
	type out struct {
		Codes []string
		More  bool
	}
	original := tables
	defer func() { tables = original }()
	kinds := []string{"Oil Change", "Tyre repair", "Car wash", "Óil filter", "Engine repair and oil"}
	leancontract.Replay(t, "fis1/code-search", func(c in) out {
		var entries []entry
		for i := range c.Size {
			label := fmt.Sprintf("%s %d", kinds[i%len(kinds)], i)
			entries = append(entries, entry{app.CodeCandidate{Code: fmt.Sprint(100000 + 37*i), Label: label},
				municipalities.Fold(label)})
		}
		tables = func() map[string]table { return map[string]table{app.CodeNBS: {"2026-01-01", "source", entries}} }
		answer, usable := Search(app.CodeQuery{Table: app.CodeNBS, Query: c.Query})
		if usable != (c.Size > 0) {
			t.Errorf("a table of %d entries is usable: %v", c.Size, usable)
		}
		if usable && (answer.Edition != "2026-01-01" || answer.SourceHash != "source" || answer.Currency != "UNCONFIRMED") {
			t.Errorf("the answer does not say its source: %+v", answer)
		}
		got := out{Codes: []string{}, More: answer.More}
		for _, candidate := range answer.Candidates {
			got.Codes = append(got.Codes, candidate.Code)
		}
		return got
	})
}
