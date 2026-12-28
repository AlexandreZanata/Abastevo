//go:build integration

package read

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

// The extra row establishes that there is another page. Its identifier
// and official evidence belong to that page alone.
func TestSearchEnrichesOnlyVisibleStations(t *testing.T) {
	pool := freshPool(t)
	stageHandoff(t, pool)
	for _, f := range []application.SearchFilter{
		{Limit: 1},
		{Limit: 1, Municipality: "3550308"},
		{Limit: 1, Q: "RST09"},
	} {
		tracer := &searchTracer{name: "SearchPageReferences"}
		reader := tracedReader(t, pool, tracer)
		for i := range 3 {
			got, key, err := reader.Search(t.Context(), f)
			if err != nil || len(got) != 1 || got[0].Official == nil || ((i < 2) != (key != "")) {
				t.Fatalf("page %d: %d rows, %v", i, len(got), err)
			}
			if len(tracer.args) != 1 {
				t.Fatal("missing reference query")
			}
			ids, ok := tracer.args[0].([]pgtype.UUID)
			if !ok || len(ids) != 1 || uuidString(ids[0]) != got[0].ID {
				t.Errorf("page %d: enriched %d identifiers for one station", i, len(ids))
			}
			f.AfterID = key
		}
	}
}
