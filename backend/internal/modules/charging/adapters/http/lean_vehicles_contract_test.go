package http

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"

	chargingdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanVehiclesChargeRank(t *testing.T) {
	router := chi.NewRouter()
	RankHandler{}.RegisterRankRoutes(router)
	type place struct {
		Index int
		Total *int64
	}
	leancontract.Replay(t, "vehicles/charge-rank", func(totals []*int64) []place {
		scenario := testScenario()
		one := int64(1)
		scenario.EnergyWh = &one
		var tariffs []chargingdomain.Tariff
		for _, total := range totals {
			tariff := testTariff("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", 100, "STANDARD")
			tariff.Components[0].RateCentavos = chargingdomain.Rational{Numerator: "0", Denominator: "1"}
			if total == nil {
				tariff.MandatoryComponentsComplete = false
			} else {
				tariff.Components[0].RateCentavos.Numerator = strconv.FormatInt(*total, 10)
			}
			tariffs = append(tariffs, tariff)
		}
		raw, err := json.Marshal(map[string]any{"tariffs": tariffs, "scenario": scenario})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/v1/charging/tariffs/rank", bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, request)
		var body struct{ Items []rankedEstimate }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 200 {
			t.Fatalf("%d %s %v", w.Code, w.Body, err)
		}
		var got []place
		for _, item := range body.Items {
			one := place{Index: item.Index}
			if (item.State == "KNOWN") != (item.Value != nil) {
				t.Errorf("%s with value %v", item.State, item.Value)
			}
			if item.Value != nil {
				total, err := strconv.ParseInt(item.Value.Numerator, 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				one.Total = &total
			}
			got = append(got, one)
		}
		return got
	})
}
