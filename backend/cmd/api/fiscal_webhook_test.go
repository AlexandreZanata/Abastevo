package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	identityhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/http"
)

type unread struct{ touched atomic.Bool }

func (u *unread) Read([]byte) (int, error) { u.touched.Store(true); return 0, io.EOF }

func hook(h http.Handler, address string, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/v1/fiscal/webhook", body)
	r.RemoteAddr = address
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// B-BR-FIS-116.
func TestFiscalWebhookBoundsOneAddressBeforeItsBody(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var reached, refused atomic.Int32
	h := fiscalWebhookGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
	}), identityhttp.Resolver{}.ClientIP, func(kind string) {
		if kind != "fiscal-webhook" {
			t.Error("wrong kind", kind)
		}
		refused.Add(1)
	}, func() time.Time { return now })
	var group sync.WaitGroup
	for range fiscalHookBurst + 20 {
		group.Go(func() {
			body := &unread{}
			w := hook(h, "192.0.2.1:4000", body)
			if w.Code == 200 {
				return
			}
			if w.Code != 429 || w.Header().Get("Retry-After") != "1" || w.Header().Get("Cache-Control") != "no-store" || w.Body.Len() != 0 || body.touched.Load() {
				t.Error("unsafe refusal", w.Code)
			}
		})
	}
	group.Wait()
	if reached.Load() != fiscalHookBurst || refused.Load() != 20 {
		t.Fatal("wrong allowance", reached.Load(), refused.Load())
	}
	if hook(h, "192.0.2.2:4000", nil).Code != 200 {
		t.Fatal("one address refused another")
	}
	now = now.Add(fiscalHookEvery + time.Millisecond)
	if hook(h, "192.0.2.1:4000", nil).Code != 200 || hook(h, "192.0.2.1:4000", nil).Code != 429 {
		t.Fatal("wrong refill")
	}
	body, before := &unread{}, reached.Load()
	if hook(h, "invalid", body).Code != 503 || body.touched.Load() || reached.Load() != before {
		t.Fatal("unresolved address reached the receiver")
	}
}

func TestFiscalWebhookBoundsConcurrentDeliveries(t *testing.T) {
	hold := make(chan struct{})
	entered := make(chan struct{}, 2*fiscalHookSlots)
	var running, peak atomic.Int32
	h := fiscalWebhookGuard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := running.Add(1)
		defer running.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		entered <- struct{}{}
		<-hold
	}), identityhttp.Resolver{}.ClientIP, nil, nil)
	var group sync.WaitGroup
	for range fiscalHookSlots {
		group.Go(func() { hook(h, "192.0.2.1:4000", nil) })
	}
	for range fiscalHookSlots {
		<-entered
	}
	body := &unread{}
	w := hook(h, "192.0.2.9:4000", body)
	if w.Code != 503 || w.Header().Get("Retry-After") == "" || body.touched.Load() {
		t.Error("a full receiver read another body", w.Code)
	}
	close(hold)
	group.Wait()
	if hook(h, "192.0.2.9:4000", nil).Code != 200 || peak.Load() != fiscalHookSlots {
		t.Error("places were not released", peak.Load())
	}
}
