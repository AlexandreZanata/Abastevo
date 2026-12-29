package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"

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
	for i := range fiscalHookSlots {
		group.Go(func() { hook(h, fmt.Sprintf("192.0.2.%d:4000", i+1), nil) })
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

// Two addresses send false posts at their full allowance and never finish a
// body. The deliveries of the provider still find a place at once.
func TestFiscalWebhookKeepsPlacesFromSlowAddresses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const provider = "192.0.2.9:4000"
		h := fiscalWebhookGuard(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if r.RemoteAddr != provider {
				time.Sleep(2 * time.Second) // the receiver gives up on the body
			}
		}), identityhttp.Resolver{}.ClientIP, nil, nil)
		var group sync.WaitGroup
		for _, address := range []string{"192.0.2.1:4000", "192.0.2.2:4000"} {
			for i := range fiscalHookBurst + 90 {
				group.Go(func() {
					time.Sleep(time.Duration(max(0, i-fiscalHookBurst)) * fiscalHookEvery)
					hook(h, address, nil)
				})
			}
		}
		for range 10 {
			time.Sleep(2900 * time.Millisecond)
			start := time.Now()
			if w := hook(h, provider, nil); w.Code != 200 || time.Since(start) != 0 {
				t.Errorf("a real delivery got %d after %s", w.Code, time.Since(start))
			}
		}
		group.Wait()
	})
}

func TestFiscalWebhookQueuesTheBurstOfOneAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		work := 100 * time.Millisecond
		var refused atomic.Int32
		h := fiscalWebhookGuard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(work) }),
			identityhttp.Resolver{}.ClientIP, func(string) { refused.Add(1) }, nil)
		send := func(count int) (served int) {
			var ok atomic.Int32
			var group sync.WaitGroup
			for range count {
				group.Go(func() {
					body := &unread{}
					w := hook(h, "192.0.2.1:4000", body)
					if w.Code == 200 {
						ok.Add(1)
					} else if w.Code != 429 || w.Header().Get("Retry-After") != "2" || w.Header().Get("Cache-Control") != "no-store" || body.touched.Load() {
						t.Error("unsafe refusal", w.Code, w.Header())
					}
				})
			}
			group.Wait()
			return int(ok.Load())
		}
		// One payment sends several events together, often from one address.
		if served := send(12); served != 12 || refused.Load() != 0 {
			t.Error("an ordinary burst was refused", served)
		}
		work = time.Minute
		if served := send(5); served != fiscalHookShare || refused.Load() != 5-fiscalHookShare {
			t.Error("wrong share of one address", served, refused.Load())
		}
	})
}

func TestFiscalWebhookSharesForgetIdleAddresses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := addressShares{open: map[string]*addressShare{}}
		var leaves []func()
		for range fiscalHookShare {
			leave, ok := s.enter(t.Context(), "a")
			if !ok {
				t.Fatal("a free place was refused")
			}
			leaves = append(leaves, leave)
		}
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		if _, ok := s.enter(gone, "a"); ok {
			t.Error("a sender that left got a place")
		}
		if _, ok := s.enter(t.Context(), "a"); ok || s.open["a"].users != fiscalHookShare {
			t.Error("a refused delivery is still counted")
		}
		for _, leave := range leaves {
			leave()
		}
		if len(s.open) != 0 {
			t.Error("an idle address stays in memory")
		}
	})
}

// fiscalTestBilling configures an invented sandbox. No provider is called.
func fiscalTestBilling() map[string]string {
	const prefix = "ANPFUEL_FISCAL_"
	settings := map[string]string{prefix + "MODE": "test", prefix + "WEBHOOK_SECRET": "whsec_" + strings.Repeat("s", 32),
		prefix + "PORTAL_URL": "https://billing.stripe.com/p/login/test_portal"}
	for _, plan := range []string{"STARTER", "BUSINESS", "SCALE"} {
		settings[prefix+plan+"_PRICE_ID"] = "price_" + plan
		settings[prefix+plan+"_LINK_ID"] = "plink_" + plan
		settings[prefix+plan+"_LINK_URL"] = "https://buy.stripe.com/test_" + plan
	}
	return settings
}

// B-BR-FIS-190: test billing alone mounts the webhook, with the workspace open
// or closed. The empty request to the panel route is the check that the
// runbook uses to tell a closed server from an open one.
func TestFiscalSurfacesFollowTheSwitchAndTestBilling(t *testing.T) {
	const company = "10000000-0000-4000-8000-000000000001"
	for _, tc := range []struct {
		open                   string
		billing                bool
		webhook, panel, signed int
	}{
		{"false", false, 404, 404, 404},
		{"true", false, 404, 400, 404},
		{"false", true, 400, 404, 404},
		{"true", true, 400, 400, 400},
	} {
		t.Run(fmt.Sprintf("open=%s billing=%t", tc.open, tc.billing), func(t *testing.T) {
			settings := map[string]string{}
			if tc.billing {
				settings = fiscalTestBilling()
			}
			settings["ANPFUEL_FISCAL_ENABLED"] = tc.open
			composedAPI(t, settings, func(router chi.Router) {
				for path, want := range map[string]int{"/v1/fiscal/webhook": tc.webhook, "/v1/orgs/" + company + "/fiscal/overview/read": tc.panel,
					"/v1/fiscal/organizations/" + company + "/overview/read": tc.signed} {
					w := httptest.NewRecorder()
					router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "https://company.example.invalid"+path, nil))
					if w.Code != want {
						t.Errorf("%s answered %d, want %d: %s", path, w.Code, want, w.Body)
					}
				}
			})
		})
	}
}
