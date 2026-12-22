package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A large request waits for no one: beyond the slots it is refused before its
// body is read, while small requests always pass.
func TestDocumentSlotsBoundLargeBodies(t *testing.T) {
	entered, leave := make(chan struct{}), make(chan struct{})
	handler := documentSlots(1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Hold") != "" {
			entered <- struct{}{}
			<-leave
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	send := func(size int64, hold string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/profile/claims/x/proof", strings.NewReader("{}"))
		r.ContentLength = size
		r.Header.Set("Hold", hold)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	first := make(chan int, 1)
	go func() { first <- send(1<<20, "yes").Code }()
	<-entered
	for _, size := range []int64{1 << 20, -1} {
		if w := send(size, ""); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
			t.Fatalf("size %d answered %d", size, w.Code)
		}
	}
	if w := send(512, ""); w.Code != http.StatusNoContent {
		t.Fatalf("a small request answered %d", w.Code)
	}
	close(leave)
	if code := <-first; code != http.StatusNoContent {
		t.Fatalf("the held request answered %d", code)
	}
	if w := send(1<<20, ""); w.Code != http.StatusNoContent {
		t.Fatalf("the slot was not returned: %d", w.Code)
	}
}
