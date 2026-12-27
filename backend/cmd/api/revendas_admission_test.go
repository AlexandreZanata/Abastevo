package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	revendashttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendas/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/loadshed"
	"github.com/go-chi/chi/v5"
)

// The Revendas catalog has no database dependency. Even when no reference
// slots are available, visitors can see the price and the sales switch.
func TestRevendasCatalogDuringReferenceSaturation(t *testing.T) {
	router := chi.NewRouter()
	router.Use(loadshed.New(map[string]int{roomReference: 0}, 0, readRoom, nil).Middleware)
	revendashttp.Handler{}.RegisterRoutes(router)

	for _, path := range []string{"/v1/revendas/proposals/example", "/v1/pauta/catalog", "/v1/prices/ranking"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
			t.Errorf("%s should keep its database admission check, got %d", path, w.Code)
		}
	}
	const catalog = "/v1/revendas/catalog"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, catalog, nil))
	var got struct {
		Amount int64 `json:"amount_centavos"`
		Sales  *bool `json:"sales"`
	}
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Amount != 7990 || got.Sales == nil || *got.Sales {
		t.Fatalf("catalog = %d %v %s", w.Code, w.Header(), w.Body)
	}
	if rule := sharedPublicRead(catalog); rule.Shared || rule.Lifetime > 0 {
		t.Fatal("the sales switch must stay out of the shared cache")
	}
}

func TestRevendasCatalogRetainsItsOwnAdmissionLimit(t *testing.T) {
	const path = "/v1/revendas/catalog"
	room := readRoom(httptest.NewRequest(http.MethodGet, path, nil))
	if room == "" || room == roomReference || readRooms[room] != 3 {
		t.Fatalf("catalog needs three independent places, got %q (%d)", room, readRooms[room])
	}
	overloaded := loadshed.New(map[string]int{room: 0}, 0, readRoom, nil)
	w := httptest.NewRecorder()
	overloaded.Middleware(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
		t.Fatalf("busy catalog must bound its own queue: %d", w.Code)
	}
}
