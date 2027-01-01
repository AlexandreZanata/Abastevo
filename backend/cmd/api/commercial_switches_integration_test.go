//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
)

// BR-API-014: each switch of the commercial API closes its own part. Without
// signup the customers of today keep their keys and may buy; without sales
// they keep their keys and a new one may enter; without the whole API the
// other products answer as before. Every process runs on the same database.
func TestCommercialSwitchesAreIndependent(t *testing.T) {
	const origin = "https://developers.test.invalid"
	ownerDSN, owner := migratedDatabase(t, "api_switches")
	if _, err := owner.Exec(t.Context(), expectedReadsSeed); err != nil {
		t.Fatal(err)
	}
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	settings := []string{"ANPFUEL_ENTERPRISE_ENABLED=true", "ANPFUEL_DATA_API_PORTAL_ORIGIN=" + origin,
		"ANPFUEL_DATA_KEY_VERIFIER_SECRET=" + strings.Repeat("v", 40), "ANPFUEL_DATA_API_BILLING_MODE=test",
		"ANPFUEL_DATA_API_STRIPE_WEBHOOK_SECRET=whsec_synthetic_switches", "ANPFUEL_DATA_API_STRIPE_PORTAL_URL=https://billing.stripe.com/p/login/test_api"}
	for _, plan := range []string{"STARTER", "BUSINESS", "SCALE"} {
		name := strings.ToLower(plan)
		settings = append(settings, "ANPFUEL_DATA_API_"+plan+"_PRICE_ID=price_"+name, "ANPFUEL_DATA_API_"+plan+"_LINK_ID=plink_"+name,
			"ANPFUEL_DATA_API_"+plan+"_LINK_URL=https://buy.stripe.com/test_"+name)
	}
	start := func(api, signup, sales bool) apiHarness {
		t.Helper()
		h, _ := startAPIProcess(t, login.dsn(t, ownerDSN), append(settings[:len(settings):len(settings)], fmt.Sprint("ANPFUEL_DATA_API_ENABLED=", api),
			fmt.Sprint("ANPFUEL_DATA_API_FREE_SIGNUP_ENABLED=", signup), fmt.Sprint("ANPFUEL_DATA_API_SALES=", sales))...)
		return h
	}
	type session struct{ family, access string }
	all := start(true, true, true)
	person := func(name string) session {
		t.Helper()
		_, got := all.accountLogin(name)
		return session{got["family_id"].(string), got["access_token"].(string)}
	}
	ask := func(h apiHarness, s session, op string, with map[string]any) (int, map[string]any) {
		t.Helper()
		body := map[string]any{"family_id": s.family, "access_token": s.access}
		for key, value := range with {
			body[key] = value
		}
		raw, _ := json.Marshal(body)
		request := h.req(http.MethodPost, "/v1/developer/"+op, raw)
		request.Header.Set("Origin", origin)
		return answered(t, h, request)
	}
	terms := map[string]any{"name": "Synthetic customer", "use_case": "Synthetic analysis", "terms_version": domain.TermsVersion, "terms_sha256": domain.TermsDigest()}

	customer := person("switchcustomer")
	if code, body := ask(all, customer, "workspace/create", terms); code != http.StatusOK {
		t.Fatal("signup", code, body)
	}
	code, issued := ask(all, customer, "keys/issue", map[string]any{"label": "synthetic"})
	key, _ := issued["bearer"].(string)
	if code != http.StatusOK || key == "" {
		t.Fatal("key", code, issued)
	}
	others := []string{"/v1/stations?state=MT&municipality_code=5107925", "/v1/public/fuel-prices?fuel=gasolina&city=5107925", "/v1/community/summary?state=MT&municipality_code=5107925",
		"/v1/revendas/catalog", "/v1/pauta/catalog"}
	plain := func(raw []byte) any {
		var body any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err, string(raw))
		}
		return comparableBody(body)
	}
	before := map[string]string{}
	for _, path := range others {
		response, raw := probe(t, all, http.MethodGet, path, nil)
		if response.StatusCode != http.StatusOK {
			t.Fatal(path, response.StatusCode, string(raw))
		}
		before[path] = fmt.Sprint(response.StatusCode, plain(raw))
	}

	newcomer := person("switchfirst")
	for n, c := range []struct {
		name               string
		api, signup, sales bool
	}{{"everything on", true, true, true}, {"signup off", true, false, true}, {"sales off", true, true, false}, {"the whole API off", false, false, false}} {
		h := all
		if n > 0 {
			h = start(c.api, c.signup, c.sales)
		}
		want := func(on bool, off int) int {
			if !c.api {
				return http.StatusNotFound
			}
			if on {
				return http.StatusOK
			}
			return off
		}
		request := h.req(http.MethodGet, "/v1/data/stations?uf=MT", nil)
		request.Header.Set("Authorization", "Bearer "+key)
		if code, body := answered(t, h, request); code != want(true, 0) {
			t.Error(c.name, "data of a customer", code, body)
		}
		for _, op := range []string{"workspace/read", "keys/list", "usage/read", "billing/status"} {
			if code, body := ask(h, customer, op, nil); code != want(true, 0) {
				t.Error(c.name, op, code, body)
			}
		}
		if code, body := ask(h, newcomer, "workspace/create", terms); code != want(c.signup, http.StatusServiceUnavailable) {
			t.Error(c.name, "new signup", code, body)
		} else if code == http.StatusOK {
			newcomer = person(fmt.Sprint("switchnext", n))
		}
		if code, body := ask(h, customer, "billing/checkout", map[string]any{"plan_code": domain.PlanStarter}); code != want(c.sales, http.StatusServiceUnavailable) {
			t.Error(c.name, "sale", code, body)
		}
		if code, body := answered(t, h, h.req(http.MethodGet, "/v1/developer/billing/catalog", nil)); code != want(true, 0) || c.api && (body["sales"] != c.sales || body["free_signup"] != c.signup) {
			t.Error(c.name, "catalog", code, body)
		}
		company := &companyClient{h: h}
		company.post("/v1/org-access/session/login", map[string]any{"family_id": customer.family, "access_token": customer.access}, http.StatusOK)
		company.post("/v1/org-access/organizations/setups/list", map[string]any{}, http.StatusOK)
		for _, path := range others {
			response, raw := probe(t, h, http.MethodGet, path, nil)
			if got := fmt.Sprint(response.StatusCode, plain(raw)); got != before[path] {
				t.Errorf("%s: %s\n before %s\n  after %s", c.name, path, before[path], got)
			}
		}
	}
}

func answered(t *testing.T, h apiHarness, request *http.Request) (int, map[string]any) {
	t.Helper()
	response, err := h.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	return response.StatusCode, body
}
