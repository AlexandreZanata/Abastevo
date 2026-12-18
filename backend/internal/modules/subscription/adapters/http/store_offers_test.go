package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
)

type offerProbe struct {
	apiProbe
	offers []app.Offer
}

func (o *offerProbe) Offers(p app.Principal) []app.Offer {
	if p.AccountID != owner {
		return nil
	}
	return o.offers
}

func TestStatusListsStoreOffersForTheOwner(t *testing.T) {
	probe := &offerProbe{offers: []app.Offer{
		{Provider: "play", Products: []app.Product{{ProductID: "abastevo_premium", PlanIDs: []string{"monthly"}}}, AccountBinding: strings.Repeat("a", 64), ManagementURL: "https://play.google.com/store/account/subscriptions?package=com.anpfuel.app"},
		{Provider: "app_store", Products: []app.Product{{ProductID: "com.anpfuel.app.premium.monthly", PlanIDs: []string{}}}, AccountBinding: "6f1c2b8e-6d2a-8c3e-9a41-2b7d5e0c1f34", ManagementURL: "https://apps.apple.com/account/subscriptions"},
	}}
	h := Handler{Service: probe, Sessions: handler(&probe.apiProbe).Sessions}
	w := request(h, "/v1/premium/status", sessionBody())
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body.String())
	}
	var response struct {
		Offers []app.Offer `json:"store_offers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.Offers) != 2 ||
		response.Offers[1].Provider != "app_store" || response.Offers[1].Products[0].ProductID != "com.anpfuel.app.premium.monthly" {
		t.Fatalf("offers %+v %v", response.Offers, err)
	}
}

func TestStatusWithoutStoresListsNoOffers(t *testing.T) {
	w := request(handler(&apiProbe{}), "/v1/premium/status", sessionBody())
	if !strings.Contains(w.Body.String(), `"store_offers":[]`) {
		t.Fatalf("unconfigured stores must list an empty array: %s", w.Body.String())
	}
}

func TestPurchaseCarriesProviderAndRejectsUnknownStore(t *testing.T) {
	signed := func(*http.Request, string) (string, string, error) { return foreignOwner, operation, nil }
	base := strings.TrimSuffix(sessionBody(), "}") + `,"operation_id":"` + operation + `","purchase_token":"2000000123456789"`
	s := &apiProbe{}
	h := handler(s)
	h.SignedOwner = signed
	if w := request(h, "/v1/premium/purchases/verify", base+`,"provider":"app_store"}`); w.Code != 200 || s.command.Provider != "app_store" {
		t.Fatalf("app store command: %d %+v", w.Code, s.command)
	}
	if w := request(h, "/v1/premium/purchases/verify", base+`}`); w.Code != 200 || s.command.Provider != "" {
		t.Fatalf("legacy command must default to Play: %d %+v", w.Code, s.command)
	}
	before := s.calls
	if w := request(h, "/v1/premium/purchases/verify", base+`,"provider":"web"}`); w.Code != 400 || s.calls != before {
		t.Fatalf("web provider reached admission: %d", w.Code)
	}
}

type publicProbe struct {
	apiProbe
	offers []app.Offer
}

func (p *publicProbe) PublicOffers() []app.Offer { return p.offers }

func catalogRequest(h Handler, method string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	h.RegisterRoutes(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(method, "/v1/premium/catalog", nil))
	return w
}

// B-BR-STORE-14: anonymous, cacheable for five minutes, never an account binding.
func TestCatalogListsPublicOffersWithoutBinding(t *testing.T) {
	probe := &publicProbe{offers: []app.Offer{{Provider: "play", Products: []app.Product{{ProductID: "abastevo_premium", PlanIDs: []string{"monthly", "yearly"}}}}}}
	w := catalogRequest(Handler{Service: probe}, http.MethodGet)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=300" || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d headers %v", w.Code, w.Header())
	}
	body := w.Body.String()
	if body != `{"store_offers":[{"provider":"play","products":[{"product_id":"abastevo_premium","plan_ids":["monthly","yearly"]}]}]}` {
		t.Fatalf("body %s", body)
	}
	if strings.Contains(body, "account_binding") || strings.Contains(body, "management_url") {
		t.Fatalf("public catalog leaks owner fields: %s", body)
	}
	if w := catalogRequest(Handler{Service: probe}, http.MethodPost); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST catalog: %d", w.Code)
	}
}

func TestCatalogWithoutPublicStoresIsEmpty(t *testing.T) {
	if w := catalogRequest(Handler{Service: &apiProbe{}}, http.MethodGet); w.Code != 200 || w.Body.String() != `{"store_offers":[]}` {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if w := catalogRequest(Handler{Service: &publicProbe{}}, http.MethodGet); w.Body.String() != `{"store_offers":[]}` {
		t.Fatalf("nil offers must encode as an empty list: %s", w.Body.String())
	}
}
