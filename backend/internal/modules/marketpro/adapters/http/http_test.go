package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

func TestMarketProRejectsInvalidProofAndInput(t *testing.T) {
	const body = `{"family_id":"family","access_token":"proof"}`
	over := func(*http.Request) (time.Duration, error) { return time.Minute + 1, nil }
	h := Handler{Service: billing.New(nil, billing.Config{}), AnalysisBudget: over, PaymentBudget: over,
		Validate: func(_ context.Context, family, token string) (string, error) {
			if token == "down" {
				return "", httpapi.ErrProofUnavailable
			}
			if family == "family" && token == "proof" {
				return "valid", nil
			}
			return "", errors.New("bad proof")
		}, Logout: func(_ context.Context, f string) error {
			if f != "family" {
				t.Fatal("family mismatch")
			}
			return nil
		}}
	r := chi.NewRouter()
	h.RegisterRoutes(r)
	r.Method("POST", "/v1/market/pro/compare", h.Guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("leaked data") })))
	for _, tc := range []struct {
		op, body, token string
		status          int
	}{
		{"checkout", body, "", 429}, {"portal", body, "", 429}, {"logout", body, "", 204},
		{"checkout", strings.Replace(body, "proof", "invalid", 1), "", 401}, {"checkout", strings.Replace(body, "proof", "down", 1), "", 503},
		{"status", strings.Replace(body, "}", `,"customer":"cus_injected"}`, 1), "", 400},
		{"status", strings.Replace(body, "}", `,"family_id":"second"}`, 1), "", 400},
		{"status", strings.Repeat("x", 4097), "", 413}, {"status", body, "wrong-origin", 403},
		{"status?access_token=x", body, "", 400}, {"compare", "{}", "", 401}, {"compare", "{}", "bad", 401},
		{"compare", "{}", "missing-query", 400}, {"compare", "{}", "proof", 429}, {"compare", "{}", "duplicate", 401},
		{"webhook", "{}", "", 503},
	} {
		req := httptest.NewRequest("POST", "/v1/market/pro/"+tc.op, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://abastevo.com.br")
		if tc.token == "wrong-origin" {
			req.Header.Add("Origin", "https://other.invalid")
		}
		if tc.op == "compare" && tc.token != "" {
			req.Header.Set("X-Abastevo-Family", "family")
			req.Header.Set("Authorization", "Bearer proof")
			if tc.token == "duplicate" {
				req.Header.Add("Authorization", "Bearer proof")
			}
			if tc.token == "bad" {
				req.Header.Set("Authorization", "Bearer bad")
			}
			if tc.token != "missing-query" {
				req = WithQuery(req, []byte("{}"))
			}
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != tc.status || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "proof") {
			t.Errorf("%s %s: %d", tc.op, tc.token, rec.Code)
		}
		if rec.Code == 429 && rec.Header().Get("Retry-After") != "61" {
			t.Fatal("retry")
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/v1/market/pro/catalog", nil))
	if !strings.Contains(w.Body.String(), `"free_limit":10`) || !strings.Contains(w.Body.String(), `"sales":false`) {
		t.Fatal("sales disabled must keep free tier")
	}
}
