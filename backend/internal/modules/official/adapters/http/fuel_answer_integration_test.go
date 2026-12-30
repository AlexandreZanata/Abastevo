//go:build integration

package http

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	officialread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// The simple answer over a published survey: one price for each station, no
// suspended station, and a corrected survey at once.
func TestFuelAnswerOverAPublishedSurvey(t *testing.T) {
	fixture := freshRankingHTTPFixture(t)
	for key, status := range map[string]string{"d": "active", "e": "active", "f": "active", "g": "active", "h": "suspended"} {
		var id string
		if err := fixture.pool.QueryRow(context.Background(), `INSERT INTO directory_stations (id, display_name, address, state, municipality_code, status)
			VALUES (gen_random_uuid(), $1, '{}', 'SP', '3550308', $2) RETURNING id::text`, "Synthetic answer "+key, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		fixture.stations[key] = id
	}
	rows := func(corrected int64) []domain.PriceRow {
		return []domain.PriceRow{
			fixture.row(t, "a", 9000, "2025-01-07", 1), // an older visit of the same station
			fixture.row(t, "a", 5990, "2025-01-08", 2),
			fixture.row(t, "d", 6010, "2025-01-08", 3),
			fixture.row(t, "e", 6020, "2025-01-08", 4),
			fixture.row(t, "f", 6030, "2025-01-08", 5),
			fixture.row(t, "g", corrected, "2025-01-08", 6),
			fixture.row(t, "h", 1000, "2025-01-08", 7),
			fixture.row(t, "c", 6500, "2025-01-08", 8),
		}
	}
	fixture.publish(t, "sha256:answer-v1", rows(6043))

	router := chi.NewRouter()
	ranking := RankingHandler{Read: officialread.NewReader(fixture.pool), Enabled: true, Secrets: testSecrets, Cache: NewRankingCache(8, 100, time.Minute, time.Now)}
	FuelAnswerHandler{Ranking: ranking, City: func(string, string) (string, string) { return "São Paulo", "/precos/sp/sao-paulo/" }}.RegisterRoutes(router)
	type figures struct {
		Status   string
		Mean     *string `json:"mean_brl"`
		Min      *string `json:"min_brl"`
		Max      *string `json:"max_brl"`
		Stations int64
		Survey   struct{ Start, End string }
	}
	check := func(query, status, mean, low, high string, stations int64) {
		t.Helper()
		w := rankingHTTPGet(t, router, "/v1/public/fuel-prices?"+query, nil)
		var got figures
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %v %s", query, w.Code, err, w.Body)
		}
		text := func(value *string) string {
			if value == nil {
				return ""
			}
			return *value
		}
		if got.Status != status || text(got.Mean) != mean || text(got.Min) != low || text(got.Max) != high || got.Stations != stations ||
			got.Survey != struct{ Start, End string }{"2025-01-06", "2025-01-12"} {
			t.Errorf("%s: %s", query, w.Body)
		}
	}
	check("fuel=gasolina&city=3550308", "OK", "6.019", "5.990", "6.043", 5) // 30093/5 = 6018.6
	check("fuel=gasolina&state=SP", "OK", "6.019", "5.990", "6.043", 5)
	check("fuel=gasolina&state=RJ", "SMALL_SAMPLE", "", "6.500", "6.500", 1)
	check("fuel=gasolina", "OK", "6.099", "5.990", "6.500", 6) // 36593/6 = 6098.8
	check("fuel=gasolina&state=MT", "NO_DATA", "", "", "", 0)
	check("fuel=etanol", "NO_DATA", "", "", "", 0)

	fixture.publish(t, "sha256:answer-v2", rows(6100))
	check("fuel=gasolina&city=3550308", "OK", "6.030", "5.990", "6.100", 5)
}
