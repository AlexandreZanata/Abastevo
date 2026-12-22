package publiccache

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type fixture struct {
	cache   *Cache
	router  chi.Router
	calls   atomic.Int64
	now     time.Time
	pattern string
	control string
	status  int
	header  map[string]string
	body    func(call int64) string
	hold    chan struct{}
}

func newFixture(t *testing.T, maxBytes int) *fixture {
	t.Helper()
	f := &fixture{now: time.Unix(1_800_000_000, 0), control: "public, max-age=60", status: http.StatusOK,
		body: func(call int64) string { return fmt.Sprintf(`{"call":%d}`, call) }}
	f.cache = New(maxBytes, 15*time.Second, func(p string) bool { return strings.HasPrefix(p, "/v1/stations") }, func() time.Time { return f.now })
	f.router = chi.NewRouter()
	f.router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			f.pattern = chi.RouteContext(r.Context()).RoutePattern()
		})
	}, f.cache.Middleware)
	handler := func(w http.ResponseWriter, r *http.Request) {
		call := f.calls.Add(1)
		if f.hold != nil {
			<-f.hold
		}
		for name, value := range f.header {
			w.Header().Set(name, value)
		}
		httpapi.WriteJSON(w, r, f.status, f.control, []byte(f.body(call)))
	}
	f.router.Get("/v1/stations/{id}", handler)
	f.router.Get("/v1/private", handler)
	return f
}

func (f *fixture) get(path string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for name, value := range header {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func TestFreshPublicReadIsSharedWithItsAge(t *testing.T) {
	f := newFixture(t, 1<<20)
	first := f.get("/v1/stations/a", nil)
	f.now = f.now.Add(9 * time.Second)
	second := f.get("/v1/stations/a", nil)
	if f.calls.Load() != 1 || second.Body.String() != first.Body.String() || second.Header().Get("ETag") != first.Header().Get("ETag") {
		t.Fatalf("calls=%d body=%q", f.calls.Load(), second.Body)
	}
	if first.Header().Get("Age") != "" || second.Header().Get("Age") != "9" || second.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("headers: %v", second.Header())
	}
	if f.pattern != "/v1/stations/{id}" {
		t.Fatalf("a hit lost its route template: %q", f.pattern)
	}
	f.now = f.now.Add(6 * time.Second)
	if third := f.get("/v1/stations/a", nil); f.calls.Load() != 2 || third.Body.String() == first.Body.String() {
		t.Fatal("entry outlived its cap")
	}
	if f.get("/v1/stations/a?x=1", nil); f.calls.Load() != 3 {
		t.Fatal("another URL shared an entry")
	}
}

func TestConditionalReadsAnswerWithoutABody(t *testing.T) {
	f := newFixture(t, 1<<20)
	etag := httpapi.ETag([]byte(`{"call":1}`))
	for name, want := range map[string]int64{"miss": 1, "hit": 1} {
		w := f.get("/v1/stations/a", map[string]string{"If-None-Match": etag})
		if w.Code != http.StatusNotModified || w.Body.Len() != 0 || f.calls.Load() != want {
			t.Fatalf("%s: status=%d body=%q calls=%d", name, w.Code, w.Body, f.calls.Load())
		}
	}
	if w := f.get("/v1/stations/a", nil); w.Code != http.StatusOK || w.Body.String() != `{"call":1}` {
		t.Fatalf("the conditional miss did not keep the full body: %d %q", w.Code, w.Body)
	}
}

func TestIdentifiedOrRefreshingReadersReachTheOrigin(t *testing.T) {
	for _, header := range []map[string]string{
		{"Authorization": "x"}, {"Cookie": "a=b"}, {"Signature": "x"}, {"X-Installation-Id": "x"},
		{"Origin": "https://abastevo.com.br"}, {"Range": "bytes=0-1"}, {"X-Unknown": "x"},
		{"Cache-Control": "no-cache"}, {"Cache-Control": "max-age=0"}, {"Pragma": "no-cache"},
	} {
		f := newFixture(t, 1<<20)
		f.get("/v1/stations/a", nil)
		if w := f.get("/v1/stations/a", header); f.calls.Load() != 2 || w.Header().Get("Age") != "" {
			t.Fatalf("%v was answered from the shared cache", header)
		}
	}
}

func TestUnshareableResponsesAreNeverKept(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"no-store":   func(f *fixture) { f.control = "no-store" },
		"private":    func(f *fixture) { f.control = "private, max-age=60" },
		"revalidate": func(f *fixture) { f.control = "public, max-age=0, must-revalidate" },
		"error":      func(f *fixture) { f.status = http.StatusNotFound },
		"cookie":     func(f *fixture) { f.header = map[string]string{"Set-Cookie": "a=b"} },
		"varying":    func(f *fixture) { f.header = map[string]string{"Vary": "Origin"} },
		"oversized":  func(f *fixture) { f.body = func(int64) string { return strings.Repeat("x", maxEntryBytes+1) } },
	} {
		f := newFixture(t, 1<<20)
		change(f)
		first, second := f.get("/v1/stations/a", nil), f.get("/v1/stations/a", nil)
		if f.calls.Load() != 2 || second.Code != f.status || first.Body.Len() == 0 || second.Header().Get("Cache-Control") != f.control {
			t.Fatalf("%s: calls=%d status=%d", name, f.calls.Load(), second.Code)
		}
	}
	f := newFixture(t, 1<<20)
	f.get("/v1/private", nil)
	if f.get("/v1/private", nil); f.calls.Load() != 2 {
		t.Fatal("a path outside the allowlist was shared")
	}
}

func TestByteBudgetEvictsTheLeastRecentlyUsed(t *testing.T) {
	f := newFixture(t, 3*(entryOverhead+64))
	for _, id := range []string{"a", "b", "c", "a", "d"} {
		f.get("/v1/stations/"+id, nil)
	}
	before := f.calls.Load()
	if f.get("/v1/stations/a", nil); f.calls.Load() != before {
		t.Fatal("the recently used entry was evicted")
	}
	if f.get("/v1/stations/b", nil); f.calls.Load() != before+1 {
		t.Fatal("the oldest entry stayed beyond the budget")
	}
	if f.cache.bytes > f.cache.maxBytes {
		t.Fatalf("bytes=%d", f.cache.bytes)
	}
	off := newFixture(t, 0)
	off.get("/v1/stations/a", nil)
	if off.get("/v1/stations/a", nil); off.calls.Load() != 2 {
		t.Fatal("a zero budget still cached")
	}
}

func TestConcurrentMissesRunOnce(t *testing.T) {
	f := newFixture(t, 1<<20)
	f.hold = make(chan struct{})
	var wg sync.WaitGroup
	bodies := make([]string, 16)
	router := chi.NewRouter()
	router.Use(f.cache.Middleware)
	router.Get("/v1/stations/{id}", func(w http.ResponseWriter, r *http.Request) {
		call := f.calls.Add(1)
		<-f.hold
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(fmt.Sprintf(`{"call":%d}`, call)))
	})
	for i := range bodies {
		wg.Go(func() {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/stations/a", nil))
			bodies[i] = w.Body.String()
		})
	}
	time.Sleep(20 * time.Millisecond)
	close(f.hold)
	wg.Wait()
	for _, body := range bodies {
		if body != `{"call":1}` {
			t.Fatalf("calls=%d body=%q", f.calls.Load(), body)
		}
	}
}

func TestAFailedLeaderDoesNotStrandFollowers(t *testing.T) {
	c := New(1<<20, time.Minute, func(string) bool { return true }, nil)
	var calls atomic.Int64
	entered, crash := make(chan struct{}), make(chan struct{})
	handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-crash
			panic("boom")
		}
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(`{}`))
	}))
	go func() {
		defer func() { _ = recover() }()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/a", nil))
	}()
	<-entered
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/a", nil))
		done <- w.Code
	}()
	close(crash)
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Fatalf("follower status %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("follower never finished")
	}
}
