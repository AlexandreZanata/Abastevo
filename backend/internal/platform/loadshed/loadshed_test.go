package loadshed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func roomOf(r *http.Request) string { return strings.TrimPrefix(r.URL.Path, "/") }

func call(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// stuck fills a room with requests that wait for release.
func stuck(t *testing.T, s *Shedder, path string, count int) (h http.Handler, release func()) {
	t.Helper()
	hold := make(chan struct{})
	entered := make(chan struct{}, count)
	h = s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path && r.Header.Get("X-Hold") != "" {
			entered <- struct{}{}
			<-hold
		}
	}))
	var wg sync.WaitGroup
	for range count {
		wg.Go(func() {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Header.Set("X-Hold", "1")
			h.ServeHTTP(httptest.NewRecorder(), r)
		})
	}
	for range count {
		<-entered
	}
	release = sync.OnceFunc(func() { close(hold); wg.Wait() })
	t.Cleanup(release)
	return h, release
}

func TestAFullRoomRefusesOnlyItsOwnReaders(t *testing.T) {
	var refused []string
	s := New(map[string]int{"slow": 2, "fast": 1}, 10*time.Millisecond, roomOf, func(room string) { refused = append(refused, room) })
	h, release := stuck(t, s, "/slow", 2)
	w := call(h, "/slow")
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "2" || w.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(w.Body.String(), `"code":"request.overloaded"`) {
		t.Fatalf("refusal: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if len(refused) != 1 || refused[0] != "slow" {
		t.Fatalf("observed refusals %v", refused)
	}
	for _, path := range []string{"/fast", "/unlisted"} {
		if w := call(h, path); w.Code != http.StatusOK {
			t.Fatalf("%s was refused because of another room: %d", path, w.Code)
		}
	}
	release()
	if w := call(h, "/slow"); w.Code != http.StatusOK {
		t.Fatalf("the room did not open again: %d", w.Code)
	}
}

func TestAShortQueueIsServedInsteadOfRefused(t *testing.T) {
	s := New(map[string]int{"slow": 1}, 10*time.Second, roomOf, nil)
	h, release := stuck(t, s, "/slow", 1)
	done := make(chan int)
	go func() { done <- call(h, "/slow").Code }()
	for s.rooms["slow"].waiting.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	release()
	if code := <-done; code != http.StatusOK {
		t.Fatalf("a waiting reader got %d", code)
	}
}

func TestTheQueueIsBoundedAndForgetsReadersWhoLeave(t *testing.T) {
	s := New(map[string]int{"slow": 1}, time.Minute, roomOf, nil)
	h, _ := stuck(t, s, "/slow", 1)
	ctx, leave := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	var served atomic.Int64
	for range maxQueue {
		wg.Go(func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/slow", nil))
			if w.Code == http.StatusOK {
				served.Add(1)
			}
		})
	}
	for s.rooms["slow"].waiting.Load() < maxQueue {
		time.Sleep(time.Millisecond)
	}
	if w := call(h, "/slow"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("the full queue answered %d", w.Code)
	}
	leave()
	wg.Wait()
	if left := s.rooms["slow"].waiting.Load(); left != 0 || served.Load() != 0 {
		t.Fatalf("waiting=%d served=%d after everyone left", left, served.Load())
	}
}

func TestAPanicFreesItsSlot(t *testing.T) {
	s := New(map[string]int{"slow": 1}, time.Millisecond, roomOf, nil)
	h := s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Panic") != "" {
			panic("boom")
		}
	}))
	func() {
		defer func() { _ = recover() }()
		r := httptest.NewRequest(http.MethodGet, "/slow", nil)
		r.Header.Set("X-Panic", "1")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}()
	if w := call(h, "/slow"); w.Code != http.StatusOK {
		t.Fatalf("a panic kept its slot: %d", w.Code)
	}
}
