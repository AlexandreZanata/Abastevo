package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	defensehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/http"
	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/publiccache"
)

const fiscalProbe = "/v1/fiscal/organizations/10000000-0000-4000-8000-000000000001/"

func TestFiscalTrafficKeepsUnrelatedYoungAnswers(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	cache := publiccache.New(1<<20, publicCacheTTL, sharedPublicRead, func() time.Time { return now })
	cache.Unseen = unseenWrite
	var reads atomic.Int32
	h := cache.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			reads.Add(1)
			w.Header().Set("Cache-Control", "public, max-age=30")
		}
		w.Write([]byte("{}"))
	}))
	send := func(method, path string) {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Cache-Control", "no-cache")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("unexpected cache status", w.Code)
		}
	}
	const path = "/v1/stations/10000000-0000-4000-8000-000000000002"
	send("GET", path)
	send("POST", fiscalProbe+"overview/read")
	send("POST", fiscalProbe+"cash/record")
	send("GET", path)
	if reads.Load() != 1 {
		t.Error("private Fiscal calls invalidated a young station record")
	}
	send("POST", "/v1/observations")
	send("GET", path)
	if reads.Load() != 2 {
		t.Error("a public contribution must still invalidate the station record")
	}
}

func TestFiscalMachineDefenseOnlyWatchesPrivateCalls(t *testing.T) {
	for _, op := range []string{"overview/read", "report/read", "stock/history", "stock/read", "operations/read", "entries/post", "drafts/create", "cash/read", "cash/movements", "cash/history", "cash/record", "cash/terms", "cash/schedule", "cash/agenda"} {
		if defenseKind("POST", fiscalProbe+op) != defensehttp.Watched {
			t.Errorf("%s counted as public write", op)
		}
	}
	if defenseKind("POST", "/v1/fiscal/webhook") != defensehttp.Webhook || unseenWrite("/v1/fiscal/organizations-other") {
		t.Fatal("broadened the machine path to unrelated endpoints")
	}
}

func TestFiscalMachineAdmissionPrecedesLookupAndSharesOneNetworkBurst(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var reached, refused atomic.Int32
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	})
	resolver := identityhttp.Resolver{}
	limits := clientAllowances(20, resolver.ClientIP, func(kind string) {
		if kind != "fiscal" {
			t.Error("incorrect refusal kind", kind)
		}
		refused.Add(1)
	}, func() time.Time { return now })
	for _, limit := range slices.Backward(limits) {
		handler = limit(handler)
	}
	send := func(address, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = address
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	var group sync.WaitGroup
	for i := range 120 {
		group.Go(func() {
			address := "[2001:db8::1]:4000"
			path := fiscalProbe + "report/read"
			if i%2 == 1 {
				address = "[2001:db8::2]:5000"
				path = "/v1/fiscal/organizations/10000000-0000-4000-8000-000000000002/cash/record"
			}
			w := send(address, path)
			if w.Code != 401 && (w.Code != 429 || w.Header().Get("Retry-After") != "1" || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("ETag") != "" || strings.TrimSpace(w.Body.String()) != `{"code":"RATE_LIMITED"}`) {
				t.Error("invalid pre-lookup refusal")
			}
		})
	}
	group.Wait()
	if reached.Load() != 100 || refused.Load() != 20 {
		t.Errorf("lookup attempts=%d refusals=%d", reached.Load(), refused.Load())
	}
	const source = "[2001:db8::1]:4000"
	if send(source, "/v1/fiscal/webhook").Code != 401 || send(source, "/v1/data/orgs/x/datasets/y").Code != 401 || send("[2001:db8:0:1::1]:4000", fiscalProbe+"cash/read").Code != 401 {
		t.Fatal("Fiscal admission affected another address or service")
	}
	now = now.Add(100 * time.Millisecond)
	if send(source, fiscalProbe+"cash/read").Code != 401 || send(source, fiscalProbe+"cash/read").Code != 429 {
		t.Error("wrong Fiscal refill rate")
	}
	before := reached.Load()
	bad := send("invalid", fiscalProbe+"cash/read")
	if bad.Code != 503 || strings.TrimSpace(bad.Body.String()) != `{"code":"UNAVAILABLE"}` || reached.Load() != before {
		t.Fatal("unresolved client reached lookup")
	}
}
