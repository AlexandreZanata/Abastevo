package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestEachKindOfWorkHasItsOwnAllowance spends one kind completely and asks
// for the others from the same address, which many people may share.
func TestEachKindOfWorkHasItsOwnAllowance(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	refusals := map[string]int{}
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, limit := range slices.Backward(clientAllowances(20, func(r *http.Request) (string, error) { return r.RemoteAddr, nil }, func(kind string) { refusals[kind]++ }, func() time.Time { return now })) {
		handler = limit(handler)
	}
	send := func(address, method, path string) int {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = address
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		cache := "no-store"
		if strings.HasPrefix(path, fiscalProbe) {
			cache = "private, no-store"
		}
		if w.Code == http.StatusTooManyRequests && (w.Header().Get("Retry-After") != "1" || w.Header().Get("Cache-Control") != cache) {
			t.Fatalf("%s %s refused without advice: %v", method, path, w.Header())
		}
		return w.Code
	}
	for i, kind := range []struct {
		name     string
		burst    int
		requests [][2]string
	}{
		{"routes", 20, [][2]string{{"GET", "/v1/road-costs/trip"}, {"GET", "/v1/road-costs/freight"}}},
		{"boards", 200, [][2]string{{"GET", "/v1/community/summary"}, {"GET", "/v1/map/assertions"}, {"GET", "/v1/community/drivers/x"}, {"GET", "/v1/forum/posts"}, {"GET", "/v1/forum/posts/x/comments"}, {"GET", "/v1/feedback/comments"}, {"GET", "/v1/contributors"}, {"GET", "/v1/observations/x/helpfulness"}}},
		{"accounts", 100, [][2]string{{"POST", "/v1/accounts/recovery"}, {"POST", "/v1/accounts/keys/login"}, {"POST", "/v1/accounts/sessions/refresh"}, {"POST", "/v1/accounts/providers/login"}, {"POST", "/v1/accounts/email/codes"}}},
		{"transfers", 200, [][2]string{{"PUT", "/v1/helpdesk/files/x/parts/0"}, {"GET", "/v1/helpdesk/content/x"}}},
		{"counts", 100, [][2]string{{"POST", "/v1/usage/web"}}},
		{"receipts", 50, [][2]string{{"POST", "/v1/reports/verify"}}},
		{"datasets", 100, [][2]string{{"POST", "/v1/data/orgs/x/datasets/y/regional-series"}}},
		{"fiscal", 100, [][2]string{{"POST", fiscalProbe + "report/read"}, {"POST", fiscalProbe + "cash/record"}}},
		{"maps", 200, [][2]string{{"GET", "/v1/map/packages/x"}, {"GET", "/v1/map/regions/x/manifest"}}},
		{"screens", 120, [][2]string{{"GET", "/v1/stations"}, {"GET", "/v1/stations/nearby"}, {"GET", "/v1/prices/ranking"}, {"GET", "/v1/public/fuel-prices"}, {"GET", "/v1/community/feed"},
			{"GET", "/v1/community/goal"}, {"GET", "/v1/community/missions"}, {"GET", "/v1/community/drivers/monthly"}}},
	} {
		address := "192.0.2." + strconv.Itoa(i+1)
		for n := range kind.burst {
			if q := kind.requests[n%len(kind.requests)]; send(address, q[0], q[1]) != http.StatusOK {
				t.Fatalf("%v: request %d of %d refused", q, n+1, kind.burst)
			}
		}
		for _, q := range kind.requests {
			if send(address, q[0], q[1]) != http.StatusTooManyRequests {
				t.Errorf("%v has no allowance", q)
			}
		}
		if refusals[kind.name] != len(kind.requests) || len(refusals) != 1 {
			t.Errorf("refusals %v, want %d of %s", refusals, len(kind.requests), kind.name)
		}
		clear(refusals)
		for _, q := range [][2]string{{"GET", "/v1/road-costs/trip"}, {"GET", "/v1/forum/posts"}, {"POST", "/v1/accounts/sessions/refresh"}, {"POST", "/v1/data/orgs/x/datasets/y/regional-series"}, {"GET", "/v1/stations/nearby"}} {
			own := slices.Contains(kind.requests, q)
			if got := send(address, q[0], q[1]); !own && got != http.StatusOK {
				t.Errorf("%v was refused because of %v", q, kind.requests[0])
			}
		}
		clear(refusals)
		if send("198.51.100.1", kind.requests[0][0], kind.requests[0][1]) != http.StatusOK {
			t.Errorf("another address was refused with %v", kind.requests[0])
		}
	}
	for _, q := range [][2]string{{"GET", "/v1/stations/x"}, {"GET", "/v1/stations/x/prices"}, {"GET", "/v1/stations/x/profile"}, {"GET", "/v1/forum/posts/x/stream"}, {"GET", "/v1/community/drivers/x/photo"}, {"POST", "/v1/accounts/profile"}, {"POST", "/v1/observations"}, {"POST", "/v1/orgs/x/stock/movements/record"}, {"GET", "/health/ready"}} {
		for range 1000 {
			if send("192.0.2.9", q[0], q[1]) != http.StatusOK {
				t.Fatalf("%v spends an allowance", q)
			}
		}
	}
	if clientAllowances(0, nil, nil, nil) != nil {
		t.Fatal("zero did not turn the allowances off")
	}
}
