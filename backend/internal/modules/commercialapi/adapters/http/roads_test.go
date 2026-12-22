package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"github.com/go-chi/chi/v5"
)

// roadRouter mounts the handlers without a key: authentication and call
// weight have their own tests.
func roadRouter(t *testing.T) http.Handler {
	t.Helper()
	service, err := roadcost.New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	h := DataHandler{Reader: &adapters.DataReader{}, CursorSecret: []byte("0123456789abcdef0123456789abcdef"), Roads: service}
	r := chi.NewRouter()
	for path, fn := range map[string]authedFn{
		"/tolls": h.listTolls, "/tolls/{toll_id}": h.tollByID, "/trips/cost": h.tripCost, "/freight/quote": h.freightQuote,
		"/freight/floor": h.freightFloor, "/vehicles/consumption": h.vehicleConsumption, "/energy/tariffs": h.energyTariffs,
	} {
		r.Get(path, func(w http.ResponseWriter, req *http.Request) { fn(w, req, adapters.AuthEntry{}) })
	}
	return r
}

func ask(handler http.Handler, path string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}

func TestRoadListsPageWithASealedCursor(t *testing.T) {
	handler := roadRouter(t)
	type page struct {
		Items      []struct{ ID, UF string }
		NextCursor string `json:"next_cursor"`
	}
	var first, second page
	recorder := ask(handler, "/tolls?state=SP&limit=5")
	if err := json.Unmarshal(recorder.Body.Bytes(), &first); err != nil || recorder.Code != http.StatusOK || len(first.Items) != 5 || first.NextCursor == "" {
		t.Fatalf("%d %v %s", recorder.Code, err, recorder.Body)
	}
	if source := recorder.Header().Get("Abastevo-Source-Attribution"); !strings.Contains(source, "OpenStreetMap") || strings.ContainsFunc(source, func(c rune) bool { return c > 126 }) {
		t.Fatalf("attribution header %q", source)
	}
	recorder = ask(handler, "/tolls?state=SP&limit=5&cursor="+first.NextCursor)
	if err := json.Unmarshal(recorder.Body.Bytes(), &second); err != nil || len(second.Items) == 0 || second.Items[0].ID <= first.Items[4].ID {
		t.Fatalf("second page: %v %s", err, recorder.Body)
	}
	if moved := ask(handler, "/tolls?state=RJ&limit=5&cursor="+first.NextCursor); moved.Code != http.StatusBadRequest {
		t.Fatalf("a cursor moved to another filter gave %d", moved.Code)
	}
	if one := ask(handler, "/tolls/"+first.Items[0].ID); one.Code != http.StatusOK {
		t.Fatalf("toll by id: %d", one.Code)
	}
	if none := ask(handler, "/tolls/nothing-here"); none.Code != http.StatusNotFound {
		t.Fatalf("unknown toll: %d", none.Code)
	}
}

func TestRoadCalculationsAndRefusals(t *testing.T) {
	handler := roadRouter(t)
	var trip struct {
		Total  int64
		Toll   struct{ Amount int64 }
		Energy *struct{ Cost int64 }
		Return *json.RawMessage `json:"return_trip"`
	}
	recorder := ask(handler, "/trips/cost?from=3550308&to=3304557&vehicle=CAR&round_trip=true&km_l_tenths=120&price_milli=6090")
	if err := json.Unmarshal(recorder.Body.Bytes(), &trip); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("%d %v %s", recorder.Code, err, recorder.Body)
	}
	if trip.Energy == nil || trip.Return == nil || trip.Total != trip.Toll.Amount+trip.Energy.Cost || trip.Toll.Amount == 0 {
		t.Fatalf("unexpected trip cost: %+v", trip)
	}
	for path, want := range map[string]int{
		"/freight/quote?from=3550308&to=3304557&axles=5&cargo=GENERAL": http.StatusOK,
		"/freight/floor":                                  http.StatusOK,
		"/energy/tariffs":                                 http.StatusOK,
		"/vehicles/consumption?brand=fiat":                http.StatusOK,
		"/vehicles/consumption?owner=x":                   http.StatusBadRequest,
		"/tolls?state=sp":                                 http.StatusBadRequest,
		"/tolls?kind=OTHER":                               http.StatusBadRequest,
		"/tolls/UPPER":                                    http.StatusBadRequest,
		"/energy/tariffs?uf=SP":                           http.StatusBadRequest,
		"/trips/cost?from=3550308&to=3304557":             http.StatusBadRequest,
		"/trips/cost?from=3550308&to=9999999&vehicle=CAR": http.StatusNotFound,
		"/trips/cost?from=3550308&to=3304557&vehicle=CAR&km_l_tenths=120": http.StatusBadRequest,
		"/freight/quote?axles=5&cargo=GENERAL":                            http.StatusBadRequest,
	} {
		if got := ask(handler, path); got.Code != want {
			t.Errorf("%s: %d, want %d: %.200s", path, got.Code, want, got.Body)
		}
	}
	off := DataHandler{Reader: &adapters.DataReader{}}
	recorder = httptest.NewRecorder()
	if code, _ := off.tripCost(recorder, httptest.NewRequest(http.MethodGet, "/", nil), adapters.AuthEntry{}); code != http.StatusServiceUnavailable {
		t.Fatalf("disabled datasets gave %d", code)
	}
}
