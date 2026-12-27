package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	roadhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"github.com/go-chi/chi/v5"
)

type alerts struct{ err error }

func (a alerts) Active(context.Context) (application.Reading, error) {
	return application.Reading{Alerts: []application.Alert{{ID: "1", Event: "Chuvas Intensas", Severity: "Perigo", Municipalities: []string{"3550308"},
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(time.Hour)}}}, a.err
}

func router(t *testing.T, source application.AlertSource) http.Handler {
	t.Helper()
	service, err := application.New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	roadhttp.Handler{Service: service, Weather: &application.Weather{Source: source, Now: time.Now}}.RegisterRoutes(r)
	return r
}

func get(t *testing.T, handler http.Handler, path string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		request.Header.Set(header[i], header[i+1])
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestCatalogsAreCacheableAndRevalidate(t *testing.T) {
	handler := router(t, alerts{})
	for _, name := range []string{"tolls", "operators", "vehicles", "energy", "motor-oils", "freight-floor", "cities", "road-graph"} {
		first := get(t, handler, "/v1/road-costs/"+name)
		etag := first.Header().Get("ETag")
		if first.Code != http.StatusOK || etag == "" || first.Header().Get("Cache-Control") != "public, max-age=3600" {
			t.Errorf("%s: %d %q", name, first.Code, etag)
		}
		if again := get(t, handler, "/v1/road-costs/"+name, "If-None-Match", etag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
			t.Errorf("%s: revalidation gave %d", name, again.Code)
		}
	}
}

func TestTripAndFreightBodies(t *testing.T) {
	handler := router(t, alerts{})
	recorder := get(t, handler, "/v1/road-costs/trip?from=3550308&to=3304557")
	var trip struct {
		From        struct{ IBGE, Name, UF string }
		Tolls       []json.RawMessage
		Totals      struct{ Car, Moto, Axle, Priced, Unknown int64 }
		Attribution string
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &trip); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("%d %v", recorder.Code, err)
	}
	if trip.From.Name != "São Paulo" || len(trip.Tolls) == 0 || trip.Totals.Car <= 0 || !strings.Contains(trip.Attribution, "OpenStreetMap") {
		t.Fatalf("unexpected trip: %+v", trip)
	}
	recorder = get(t, handler, "/v1/road-costs/freight?from=3550308&to=3304557&axles=6&cargo=GENERAL")
	var freight struct {
		Act                          string
		Displacement, Loading, Floor int64
		EmptyReturn                  int64 `json:"empty_return"`
		Toll, Total                  int64
		Trip, Diesel                 *json.RawMessage
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &freight); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("%d %v %s", recorder.Code, err, recorder.Body)
	}
	if freight.Floor != freight.Displacement+freight.Loading+freight.EmptyReturn || freight.Total != freight.Floor+freight.Toll || freight.Trip == nil || freight.Diesel != nil {
		t.Fatalf("the parts do not add up: %+v", freight)
	}
	if typed := get(t, handler, "/v1/road-costs/freight?distance_km=500&toll=12000&axles=6&cargo=GENERAL"); typed.Code != http.StatusOK {
		t.Fatalf("typed distance: %d %s", typed.Code, typed.Body)
	}
}

// Rio Bonito (RJ-124) has a car price and no price per axle: every total that
// leaves it out says so, on the way back too.
func TestTotalsSayWhichClassHasNoPrice(t *testing.T) {
	handler := router(t, alerts{})
	const rio, caboFrio = "3304557", "3300704"
	var trip struct {
		Totals struct {
			Unknown     int64
			UnknownMoto int64 `json:"unknown_moto"`
			UnknownAxle int64 `json:"unknown_axle"`
		}
	}
	recorder := get(t, handler, "/v1/road-costs/trip?from="+rio+"&to="+caboFrio)
	if err := json.Unmarshal(recorder.Body.Bytes(), &trip); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("%d %v", recorder.Code, err)
	}
	if trip.Totals.UnknownAxle != trip.Totals.Unknown+1 || trip.Totals.UnknownMoto != trip.Totals.Unknown {
		t.Fatalf("unexpected counts: %+v", trip.Totals)
	}
	type freight struct {
		Return        *int64 `json:"toll_return"`
		ReturnUnknown *int64 `json:"toll_return_unknown"`
	}
	question := "/v1/road-costs/freight?axles=5&cargo=GENERAL&from=" + caboFrio + "&to=" + rio
	for path, back := range map[string]bool{question: false, question + "&empty_return=true": true} {
		var answer freight
		recorder := get(t, handler, path)
		if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil || recorder.Code != http.StatusOK {
			t.Fatalf("%d %v", recorder.Code, err)
		}
		if back != (answer.Return != nil) || back != (answer.ReturnUnknown != nil) || (back && *answer.ReturnUnknown < 1) {
			t.Errorf("%s: %s", path, recorder.Body)
		}
	}
}

func TestInvalidQuestionsAreRefused(t *testing.T) {
	handler := router(t, alerts{})
	for path, want := range map[string]int{
		"trip?from=3550308": http.StatusBadRequest, "trip?from=3550308&to=9999999": http.StatusNotFound,
		"trip?from=3550308&to=3550308":                                     http.StatusBadRequest,
		"trip?from=3550308&to=3304557&avoid_tolls=yes":                     http.StatusBadRequest,
		"trip?from=3550308&to=3304557&lat=1":                               http.StatusBadRequest,
		"trip?from=3550308&from=1&to=3304557":                              http.StatusBadRequest,
		"freight?distance_km=100&cargo=GENERAL":                            http.StatusBadRequest,
		"freight?distance_km=100&axles=6":                                  http.StatusBadRequest,
		"freight?distance_km=100&axles=60&cargo=GENERAL":                   http.StatusBadRequest,
		"freight?distance_km=-1&axles=6&cargo=GENERAL":                     http.StatusBadRequest,
		"freight?distance_km=100&axles=6&cargo=GOLD":                       http.StatusBadRequest,
		"freight?axles=6&cargo=GENERAL":                                    http.StatusBadRequest,
		"freight?distance_km=9&from=3550308&axles=6&cargo=GENERAL":         http.StatusBadRequest,
		"freight?distance_km=9&axles=6&cargo=GENERAL&diesel_price_milli=1": http.StatusBadRequest,
		"weather-alerts":                      http.StatusBadRequest,
		"weather-alerts?municipality=sorriso": http.StatusBadRequest,
	} {
		recorder := get(t, handler, "/v1/road-costs/"+path)
		if recorder.Code != want || !strings.Contains(recorder.Body.String(), `"code":"road-costs.`) {
			t.Errorf("%s: %d %s", path, recorder.Code, recorder.Body)
		}
	}
}

func TestWeatherAlertsOfOneMunicipality(t *testing.T) {
	handler := router(t, alerts{})
	if found := get(t, handler, "/v1/road-costs/weather-alerts?municipality=3550308"); found.Code != http.StatusOK || !strings.Contains(found.Body.String(), "Chuvas Intensas") {
		t.Fatalf("%d %s", found.Code, found.Body)
	}
	if none := get(t, handler, "/v1/road-costs/weather-alerts?municipality=3304557"); none.Code != http.StatusOK || !strings.Contains(none.Body.String(), `"alerts":[]`) {
		t.Fatalf("%d %s", none.Code, none.Body)
	}
	if down := get(t, router(t, alerts{errors.New("down")}), "/v1/road-costs/weather-alerts?municipality=3550308"); down.Code != http.StatusServiceUnavailable {
		t.Fatalf("a dead source gave %d", down.Code)
	}
}
