package publiccache

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A replay owns its header slices, including append capacity. The shared
// representation must survive both the origin reusing its data and a wrapper
// editing or extending the reader's headers.
func TestReplaysOwnHeadersAndOriginBuffer(t *testing.T) {
	c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: true} }, nil)
	data := bytes.Repeat([]byte("fixture"), 4000)
	want := bytes.Clone(data)
	calls := 0
	h := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Cache-Control", "public, max-age=30")
		w.Header()["X-Parts"] = []string{"first", "second"}
		w.Header().Set("ETag", `"fixture"`)
		_, _ = w.Write(data[:31])
		_, _ = w.Write(data[31:])
		clear(data)
	}))
	for range 4 {
		w := httptest.NewRecorder()
		w.Header().Set("X-Own", "reader")
		h.ServeHTTP(w, httptest.NewRequest("GET", "/fixture", nil))
		if calls != 1 || w.Code != 200 || !bytes.Equal(w.Body.Bytes(), want) || w.Header().Get("X-Own") != "reader" || strings.Join(w.Header().Values("X-Parts"), ",") != "first,second" || w.Header().Get("ETag") != `"fixture"` {
			t.Fatal("origin or another reader changed the response")
		}
		w.Header()["X-Parts"][0] = "override"
		w.Header().Add("X-Parts", "added")
		w.Header()["Etag"][0] = "different"
		clear(w.Body.Bytes())
	}
}

func TestCopyHeaderUsesOneBackingSlice(t *testing.T) {
	src := http.Header{"A": {"1", "2"}, "B": {"3"}, "C": {"4"}, "D": nil}
	dst := http.Header{"Keep": {"yes"}}
	if n := testing.AllocsPerRun(100, func() { copyHeader(dst, src) }); n > 1 {
		t.Fatalf("header copy allocated %.1f objects", n)
	}
	for name, vs := range src {
		if len(vs) != len(dst[name]) || cap(dst[name]) != len(dst[name]) {
			t.Fatalf("shared append capacity for %s", name)
		}
	}
	dst["A"][1] = "other"
	dst.Add("B", "extra")
	if src["A"][1] != "2" || dst["C"][0] != "4" || dst["Keep"][0] != "yes" {
		t.Fatal("header aliases")
	}
}

type cacheSink struct{ h http.Header }

func (w *cacheSink) Header() http.Header            { return w.h }
func (w *cacheSink) WriteHeader(int)                {}
func (w *cacheSink) Write(data []byte) (int, error) { return len(data), nil }

func BenchmarkCacheLayer(b *testing.B) {
	for _, tc := range []struct {
		name string
		size int
		hit  bool
	}{{"hit", 4096, true}, {"miss", 65536, false}, {"small", 512, false}} {
		b.Run(tc.name, func(b *testing.B) {
			now := time.Unix(0, 0)
			c := New(1<<20, time.Second, func(string) Rule { return Rule{Shared: true} }, func() time.Time { return now })
			data := make([]byte, tc.size)
			h := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "public, max-age=60")
				w.Header().Set("ETag", `W/"stable"`)
				_, _ = w.Write(data)
			}))
			r := httptest.NewRequest("GET", "/v1/stations?state=MT", nil)
			w := &cacheSink{h: http.Header{}}
			h.ServeHTTP(w, r)
			b.ReportAllocs()
			for b.Loop() {
				if !tc.hit {
					now = now.Add(2 * time.Second)
				}
				h.ServeHTTP(w, r)
			}
		})
	}
}

func TestExcludedReadsForwardWithoutBuildingAKey(t *testing.T) {
	for _, tc := range []struct {
		name         string
		shared, auth bool
		query        string
	}{
		{"private", false, false, "private=value"},
		{"credential", true, true, "q=station"},
		{"over-budget", true, false, strings.Repeat("s", maxKeyBytes+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: tc.shared} }, nil)
			r := httptest.NewRequest("GET", "/v1/fixture?"+tc.query, nil)
			if tc.auth {
				r.Header.Set("Authorization", "Bearer synthetic")
			}
			calls := 0
			h := c.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, forwarded *http.Request) {
				if forwarded != r {
					t.Fatal("excluded request replaced")
				}
				calls++
			}))
			w := httptest.NewRecorder()
			if n := testing.AllocsPerRun(50, func() { h.ServeHTTP(w, r) }); n != 0 {
				t.Fatalf("excluded request allocated %.1f objects", n)
			}
			if calls == 0 || len(c.entries) != 0 || len(c.inflight) != 0 || c.bytes != 0 {
				t.Fatal("read did not bypass cache")
			}
		})
	}
}

func TestRetainedBodyCapacityCountsAgainstBudget(t *testing.T) {
	// One extra byte in a second write can double a buffer's capacity.
	c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: true} }, nil)
	h := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=30")
		_, _ = w.Write(make([]byte, 65536))
		_, _ = w.Write([]byte("!"))
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/fixture", nil))
	e := c.fresh("/fixture")
	if e == nil || len(e.body) != 65537 || e.body[65536] != '!' || cap(e.body) > len(e.body)*5/4 || c.bytes != entryOverhead+len(e.key)+cap(e.body) {
		t.Fatal("incorrect body or byte charge")
	}
}
