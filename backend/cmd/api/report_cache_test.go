package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/publiccache"
)

func TestReportReceiptReadsPreserveBoardCacheAndStillReachHandler(t *testing.T) {
	c := publiccache.New(1<<20, publicCacheTTL, sharedPublicRead, func() time.Time { return time.Unix(1800000000, 0) })
	c.Unseen = unseenWrite
	var reads, receipts int
	router := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/community/feed":
			reads++
			httpapi.WriteJSON(w, r, 200, "no-store", []byte(`{"posts":[]}`))
		case "/v1/reports/verify":
			receipts++
			httpapi.WriteJSON(w, r, 200, "no-store", []byte(`{"status":"REGISTERED"}`))
		default:
			w.WriteHeader(204)
		}
	}))
	call := func(method, path string) {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		if w.Code >= 300 {
			t.Fatalf("%s status %d", path, w.Code)
		}
	}
	feed := func() {
		call("GET", "/v1/community/feed?state=SP&municipality_code=3550308&fuel_product=GASOLINE_REGULAR")
	}
	feed()
	for range 100 {
		call("POST", "/v1/reports/verify")
		feed()
	}
	t.Logf("100 receipt POSTs, board loads=%d, receipt reads=%d", reads, receipts)
	if reads != 1 || receipts != 100 {
		t.Fatalf("board loads=%d, receipt reads=%d", reads, receipts)
	}
	for i, path := range []string{"/v1/admin/forum/posts", "/v1/observations", "/v1/reports/verify/"} {
		call("POST", path)
		feed()
		if reads != 2+i {
			t.Errorf("write to %s retained a stale board", path)
		}
	}
}
