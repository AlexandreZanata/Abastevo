package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Retain the exact API envelope, including the ordering used by the old map
// encoder. Empty details must remain an array, including on overload.
func TestErrorWireCompatibility(t *testing.T) {
	cases := [][]Detail{
		nil, {},
		{{Field: "municipality", Code: "required", Count: "0", Instant: "2026-12-01T00:00:00Z"}},
		{{Budget: &BudgetOverrun{
			PolicyRevision: 1, Maximum: "10",
			Lines: []BudgetOverrunLine{{LineID: "synthetic", Category: "fuel"}},
		}}},
	}
	for _, d := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("X-Request-ID", "fixture")
		w := httptest.NewRecorder()
		w.Header().Set("Retry-After", "2")
		msg := "message with <&> and \"quotes\" and a line\n"
		WriteError(w, r, 503, "request.overloaded", msg, d)
		if d == nil {
			d = []Detail{}
		}
		want, err := json.Marshal(map[string]any{"error": map[string]any{"trace_id": "fixture", "message": msg, "code": "request.overloaded", "details": d}})
		if err != nil || w.Code != 503 || !bytes.Equal(w.Body.Bytes(), want) || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Retry-After") != "2" || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("response changed: %d %s %v", w.Code, w.Body, w.Header())
		}
	}
}

func TestEntityTagBytesAndConditionalCost(t *testing.T) {
	for _, size := range []int{0, 1, 63, 64, 65, 1024, 262144} {
		data := bytes.Repeat([]byte{0x80}, size)
		want := fmt.Sprintf(`W/"%x"`, sha256.Sum256(data))
		if got := ETag(data); got != want {
			t.Errorf("%d: %s vs %s", size, got, want)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	tag := ETag([]byte("stable"))
	// A long list must not allocate a temporary slice of all alternatives.
	r.Header.Set("If-None-Match", strings.Repeat(`"older", `, 256)+strings.TrimPrefix(tag, "W/"))
	if n := testing.AllocsPerRun(50, func() {
		if !IfNoneMatch(r, tag) {
			t.Fatal("last tag missed")
		}
	}); n != 0 {
		t.Fatalf("conditional matching allocated %.1f objects", n)
	}
}

type responseSink struct{ header http.Header }

func (w responseSink) Header() http.Header            { return w.header }
func (w responseSink) Write(data []byte) (int, error) { return len(data), nil }
func (w responseSink) WriteHeader(int)                {}

func BenchmarkAPIResponse(b *testing.B) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Request-ID", "fixture")
	w := responseSink{header: http.Header{}}
	b.Run("overload", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			WriteError(&w, r, 503, "request.overloaded", "too many readers right now, try again shortly", nil)
		}
	})
	payload := []byte(`{"id":"fixture","items":[]}`)
	tag := ETag(payload)
	b.Run("small", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			WriteJSON(&w, r, 200, "public, max-age=30", payload)
		}
	})
	r.Header.Set("If-None-Match", `"previous", `+tag)
	b.Run("conditional", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			WriteJSONWithETag(&w, r, 200, "public, max-age=30", payload, tag)
		}
	})
}
