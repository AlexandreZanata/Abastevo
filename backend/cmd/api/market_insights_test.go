package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestMarketAnalysisValidatesBeforeGuard(t *testing.T) {
	lookup, err := loadFleet()
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	calls := 0
	guard := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			calls++
			if req.Header.Get("Authorization") == "" {
				w.WriteHeader(401)
				return
			}
			h.ServeHTTP(w, req)
		})
	}
	registerMarketInsights(r, guard, lookup)
	for _, tt := range []struct {
		op, body   string
		status     int
		authorized bool
	}{
		{"compare", `{"cities":["5107925","5107925"]}`, 400, true},
		{"compare", `{"cities":["5107925","MT"]}`, 400, true},
		{"compare", `{"cities":["5107925","9999999"]}`, 400, true},
		{"compare", `{"cities":["5107925","5107909"],"owner":"other"}`, 400, true},
		{"compare", `{"cities":["5107925","5107909"]}`, 401, false},
		{"compare", `{"cities":["5107925","5107909"]}`, 200, true},
		{"opportunities", `{"uf":"XX","type":""}`, 400, true},
		{"opportunities", `{"uf":"MT","type":"fake"}`, 400, true},
		{"opportunities", `{"uf":"MT","type":null}`, 400, true},
		{"opportunities?key=123", `{"uf":"MT","type":""}`, 400, true},
		{"opportunities", `{"uf":"MT","uf":"BR","type":""}`, 400, true},
		{"opportunities", `{"uf":"MT","type":""}`, 401, false},
		{"opportunities", `{"uf":"MT","type":""}`, 200, true},
		{"opportunities", `{"uf":"BR","type":""}`, 200, true},
	} {
		before := calls
		req := httptest.NewRequest("POST", "/v1/market/pro/"+tt.op, strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		if tt.authorized {
			req.Header.Set("Authorization", "Bearer example")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tt.status || (tt.status == 400) != (before == calls) || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Errorf("%s %s: %d, calls %d -> %d, headers %v", tt.op, tt.body, w.Code, before, calls, w.Header())
		}
		if w.Code == 200 && !strings.Contains(w.Body.String(), fmt.Sprintf(`"id":"%s"`, map[bool]string{true: "MT", false: "5107925"}[strings.Contains(tt.body, "BR")])) {
			t.Error("missing area")
		}
	}
	a, _ := marketComparison([]byte(`{"cities":["5107925","5107909"]}`), lookup)
	b, _ := marketComparison([]byte(`{"cities":["5107909","5107925"]}`), lookup)
	if string(a) != string(b) || len(a) == 0 {
		t.Error("set order affected billing")
	}
}
