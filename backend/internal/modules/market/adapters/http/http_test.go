package http

import (
	"github.com/go-chi/chi/v5"
	"net/http/httptest"
	"testing"
)

func TestAnonymousRead(t *testing.T) {
	router := chi.NewRouter()
	Register(router, func(id string) []byte {
		if id == "0012345" {
			return []byte(`{"total":0}`)
		}
		return nil
	})
	get := func(path, tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/v1/market/fleet/"+path, nil)
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	w := get("0012345", "")
	if w.Code != 200 || w.Body.String() != `{"total":0}` || w.Header().Get("ETag") == "" || w.Header().Get("Cache-Control") != "public, max-age=3600" {
		t.Fatal(w)
	}
	cached := get("0012345", w.Header().Get("ETag"))
	if cached.Code != 304 || cached.Body.Len() != 0 {
		t.Fatal(cached)
	}
	for _, s := range []string{"12345", "XX", "a%2Fb", "0012345.json", "12345678"} {
		if get(s, "").Code != 404 {
			t.Error(s)
		}
	}
}
