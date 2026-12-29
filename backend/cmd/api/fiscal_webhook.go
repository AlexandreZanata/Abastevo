package main

import (
	"net/http"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/loadshed"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

const (
	fiscalHookBurst = 60
	fiscalHookEvery = time.Second / 3
	fiscalHookSlots = 8
	fiscalHookWait  = 2 * time.Second
)

// fiscalWebhookGuard bounds the provider endpoint before its body is read or
// its signature checked (B-BR-FIS-116). The provider retries a refused
// delivery. At three calls a second and two seconds for a body, one address
// cannot keep all eight places once its burst is spent. This guard does not
// depend on the public read budgets.
func fiscalWebhookGuard(next http.Handler, client func(*http.Request) (string, error), refused func(kind string), now func() time.Time) http.Handler {
	subject := clientSubject(client)
	limit := readlimit.NewAllowance[string](fiscalHookBurst, fiscalHookEvery, now)
	const room = "fiscal-webhook"
	places := loadshed.New(map[string]int{room: fiscalHookSlots}, fiscalHookWait,
		func(*http.Request) string { return room }, refused).Middleware(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := subject(r)
		if id == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if wait := limit.Spend(id); wait > 0 {
			if refused != nil {
				refused(room)
			}
			w.Header().Set("Retry-After", readlimit.RetryAfter(wait))
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		places.ServeHTTP(w, r)
	})
}
