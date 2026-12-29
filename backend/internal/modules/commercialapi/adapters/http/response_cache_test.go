package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// A conditional hit must return the same ETag and private headers as a full
// response. A new revision or an expired entry must go through the builder.
func TestCommercialResponseCacheRevalidation(t *testing.T) {
	now := time.Unix(1800000000, 0)
	cache := adapters.NewResponseCache(2, 1<<20, time.Minute, func() time.Time { return now })
	h := DataHandler{Reader: &adapters.DataReader{Cache: cache}}
	calls := 0
	build := func() (any, error) { calls++; return map[string]int{"revision": calls}, nil }
	ask := func(key, condition string, wantCode int, wantHit bool, wantBody string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/v1/data/stations", nil)
		r.Header.Set("If-None-Match", condition)
		w := httptest.NewRecorder()
		status, hit := h.writeCached(w, r, key, build)
		if status != wantCode || w.Code != status || hit != wantHit || w.Body.String() != wantBody {
			t.Fatalf("status %d (wire %d), hit %t, body %s", status, w.Code, hit, w.Body)
		}
		tag := w.Header().Get("ETag")
		if tag == "" || w.Header().Get("Cache-Control") != "private, max-age=60" || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected headers %v", w.Header())
		}
		return tag
	}
	const body = `{"revision":1}`
	first := ask("old", "", 200, false, body)
	if first != httpapi.ETag([]byte(body)) {
		t.Fatal("wrong ETag")
	}
	for _, condition := range []string{first, `"different", ` + strings.TrimPrefix(first, "W/"), "*"} {
		if tag := ask("old", condition, 304, true, ""); tag != first {
			t.Fatal("ETag changed on revalidation")
		}
	}
	if tag := ask("old", `"different"`, 200, true, body); tag != first {
		t.Fatal("ETag changed on cache hit")
	}
	ask("new", first, 200, false, `{"revision":2}`)
	now = now.Add(time.Minute)
	ask("old", first, 200, false, `{"revision":3}`)
	if calls != 3 {
		t.Fatalf("built %d times", calls)
	}
}

// Reuse a buffer per client so a full hit still copies the bytes to the
// caller. Exclude the database, network and response-recorder allocations.
type stationPageWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (w *stationPageWriter) Header() http.Header         { return w.header }
func (w *stationPageWriter) WriteHeader(status int)      { w.status = status }
func (w *stationPageWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

func BenchmarkCachedStationPage(b *testing.B) {
	for _, size := range []int{1, httpapi.DefaultLimit, httpapi.MaxLimit} {
		state, city := "SP", "3550308"
		stations := make([]adapters.Station, size)
		for i := range stations {
			stations[i] = adapters.Station{
				ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1), DisplayName: fmt.Sprintf("Posto de teste %d", i+1),
				MunicipalityCode: &city, State: &state, Address: map[string]any{"city": "São Paulo", "street": "Rua de teste"},
				Status: "active", LocationQuality: "unknown", Attribution: domain.ANPAttribution,
			}
		}
		body, err := json.Marshal(map[string]any{"items": stations, "generated_at": "2026-12-22T15:00:00Z", "next_cursor": "", "attribution": domain.ANPAttribution})
		if err != nil {
			b.Fatal(err)
		}
		for _, status := range []int{http.StatusOK, http.StatusNotModified} {
			b.Run(fmt.Sprintf("rows=%d/status=%d", size, status), func(b *testing.B) {
				cache := adapters.NewResponseCache(512, 32<<20, time.Hour, nil)
				h := DataHandler{Reader: &adapters.DataReader{Cache: cache}}
				key := cacheHash("st", "version", state, "", "", fmt.Sprint(size), "")
				tag := cache.Put(key, body)
				r := httptest.NewRequest(http.MethodGet, "/v1/data/stations?state=SP", nil)
				want := len(body)
				if status == http.StatusNotModified {
					r.Header.Set("If-None-Match", tag)
					want = 0
				}
				b.ReportAllocs()
				b.ReportMetric(float64(len(body)), "payload-B")
				b.RunParallel(func(pb *testing.PB) {
					w := &stationPageWriter{header: make(http.Header)}
					w.body.Grow(want)
					for pb.Next() {
						w.body.Reset()
						code, hit := h.writeCached(w, r, key, nil)
						if !hit || code != status || w.status != code || w.body.Len() != want {
							b.Error("unexpected cached response")
							return
						}
					}
				})
			})
		}
	}
}
