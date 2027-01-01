package main

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/loadshed"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

const (
	fiscalHookBurst = 60
	fiscalHookEvery = time.Second / 3
	fiscalHookSlots = 8
	fiscalHookShare = 2 // of the slots, for one address
	fiscalHookWait  = 2 * time.Second
)

// fiscalWebhookGuard bounds the provider endpoint before its body is read or
// its signature checked (B-BR-FIS-116). The provider retries a refused
// delivery. An unsigned sender can hold a place until the body deadline, so
// one address gets a share of the places and its other deliveries wait for
// it. This guard does not depend on the public read budgets.
func fiscalWebhookGuard(next http.Handler, client func(*http.Request) (string, error), refused func(kind string), now func() time.Time) http.Handler {
	subject := clientSubject(client)
	limit := readlimit.NewAllowance[string](fiscalHookBurst, fiscalHookEvery, now)
	const room = "fiscal-webhook"
	places := loadshed.New(map[string]int{room: fiscalHookSlots}, fiscalHookWait,
		func(*http.Request) string { return room }, refused).Middleware(next)
	shares := addressShares{open: map[string]*addressShare{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := subject(r)
		if id == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		tooMany := func(wait time.Duration) {
			if refused != nil {
				refused(room)
			}
			w.Header().Set("Retry-After", readlimit.RetryAfter(wait))
			w.WriteHeader(http.StatusTooManyRequests)
		}
		if wait := limit.Spend(id); wait > 0 {
			tooMany(wait)
			return
		}
		leave, ok := shares.enter(r.Context(), id)
		if !ok {
			tooMany(time.Second)
			return
		}
		defer leave()
		places.ServeHTTP(w, r)
	})
}

// addressShares keeps an entry only while a delivery of its address waits or
// runs. The allowance bounds how many deliveries of one address can wait.
type addressShares struct {
	mu   sync.Mutex
	open map[string]*addressShare
}

type addressShare struct {
	slots chan struct{}
	users int
}

// enter waits for a place in the share of the address.
func (s *addressShares) enter(ctx context.Context, address string) (leave func(), ok bool) {
	s.mu.Lock()
	share := s.open[address]
	if share == nil {
		share = &addressShare{slots: make(chan struct{}, fiscalHookShare)}
		s.open[address] = share
	}
	share.users++
	s.mu.Unlock()
	forget := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if share.users--; share.users == 0 {
			delete(s.open, address)
		}
	}
	limit := time.NewTimer(fiscalHookWait)
	defer limit.Stop()
	select {
	case share.slots <- struct{}{}:
		return func() { <-share.slots; forget() }, true
	case <-limit.C:
	case <-ctx.Done():
	}
	forget()
	return nil, false
}
