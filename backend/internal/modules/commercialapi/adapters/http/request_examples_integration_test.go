//go:build integration

package http

import (
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
)

// Every authenticated example backed by PostGIS should return a usable
// answer on synthetic data with the same station identifiers as the sandbox.
func TestCommercialRequestExamplesWithPostGIS(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	s := domain.SandboxStations()[0]
	a.exec(`INSERT INTO directory_stations (id, display_name, municipality_code, state, status, created_at)
		VALUES ($1, $2, $3, $4, 'active', $5)`, s.ID, s.DisplayName, *s.MunicipalityCode, *s.State, a.now)
	a.exec(`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value)
		VALUES ($1, $2, 'CNPJ', $3)`, uid("cnpj", 1), s.ID, *s.CNPJ)
	a.locate(s.ID, s.Coordinates.Lat, s.Coordinates.Lon, "anp-reported")
	revision := a.week(1, firstWeek, "published", true, nil)
	a.price(revision, s.ID, "GASOLINE_REGULAR", "L", 5899, firstWeek)

	for pattern, item := range a.doc.Paths.Map() {
		if strings.HasPrefix(pattern, "/v1/data/sandbox/") || slices.Contains(item.Get.Tags, "Road costs") {
			continue
		}
		a.run(item.Get.OperationID, func(t *testing.T) {
			body := a.ok(commercialExampleURL(t, pattern, item.Get))
			if items, ok := body["items"].([]any); ok && len(items) == 0 {
				t.Error("example returned no rows for the seeded station")
			}
		})
	}
}
