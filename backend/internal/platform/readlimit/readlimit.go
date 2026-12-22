// Package readlimit bounds how fast one client address may run anonymous
// requests that cost real work. It is in-process and approximate on purpose:
// it protects the shared host from one busy client, it is not a quota. Mobile
// carriers put many people behind one address, so the allowance is generous
// and the table forgets idle clients.
package readlimit

import (
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	identity "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

const (
	// burstSeconds is how many seconds of allowance an idle client saves.
	burstSeconds = 6
	maxClients   = 16_384
)

// Allowance is a bounded table of token buckets, one per subject.
type Allowance[K comparable] struct {
	mu       sync.Mutex
	subjects map[K]*bucket
	rate     float64
	burst    float64
	now      func() time.Time
}

type bucket struct {
	tokens float64
	seen   time.Time
}

// NewAllowance lets each subject save up burst actions and regain one every
// interval. now may be nil.
func NewAllowance[K comparable](burst int, interval time.Duration, now func() time.Time) *Allowance[K] {
	if now == nil {
		now = time.Now
	}
	return &Allowance[K]{subjects: map[K]*bucket{}, rate: 1 / interval.Seconds(), burst: float64(burst), now: now}
}

// Spend takes one action and returns zero, or how long until the next one.
func (a *Allowance[K]) Spend(subject K) time.Duration {
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	b, known := a.subjects[subject]
	if !known {
		if len(a.subjects) >= maxClients {
			a.forget(now)
		}
		b = &bucket{tokens: a.burst}
		a.subjects[subject] = b
	} else {
		b.tokens = min(a.burst, b.tokens+now.Sub(b.seen).Seconds()*a.rate)
	}
	b.seen = now
	if b.tokens < 1 {
		return time.Duration((1 - b.tokens) / a.rate * float64(time.Second))
	}
	b.tokens--
	return 0
}

// forget drops subjects whose bucket is full again: they lose nothing. When
// every subject is active it starts over instead of refusing new ones.
func (a *Allowance[K]) forget(now time.Time) {
	for subject, b := range a.subjects {
		if now.Sub(b.seen).Seconds()*a.rate >= a.burst {
			delete(a.subjects, subject)
		}
	}
	if len(a.subjects) >= maxClients {
		clear(a.subjects)
	}
}

// RetryAfter renders a wait as whole seconds, rounded up.
func RetryAfter(wait time.Duration) string { return strconv.Itoa(int(wait/time.Second) + 1) }

// Limiter applies an allowance per client address (per /64 for IPv6).
type Limiter struct {
	*Allowance[netip.Prefix]
	client func(*http.Request) (string, error)
	costly func(*http.Request) bool
	// Refused, when set before the first request, observes every refusal.
	Refused func()
}

// New allows perSecond sustained reads per client. perSecond <= 0 disables the
// limiter. client resolves the billable address and costly selects requests.
func New(perSecond int, client func(*http.Request) (string, error), costly func(*http.Request) bool, now func() time.Time) *Limiter {
	if perSecond <= 0 {
		return nil
	}
	return NewBurst(perSecond, perSecond*burstSeconds, client, costly, now)
}

// NewBurst is New with an explicit saving: how many requests an idle client
// may send in one moment.
func NewBurst(perSecond, burst int, client func(*http.Request) (string, error), costly func(*http.Request) bool, now func() time.Time) *Limiter {
	if perSecond <= 0 || burst <= 0 {
		return nil
	}
	return &Limiter{NewAllowance[netip.Prefix](burst, time.Second/time.Duration(perSecond), now), client, costly, nil}
}

// Middleware refuses a client that ran out of allowance with 429.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	if l == nil || l.client == nil || l.costly == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.costly(r) {
			if wait := l.spend(r); wait > 0 {
				if l.Refused != nil {
					l.Refused()
				}
				w.Header().Set("Retry-After", RetryAfter(wait))
				httpapi.WriteError(w, r, http.StatusTooManyRequests, "request.rate-limited", "too many requests, try again shortly", nil)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Subject groups an address the way the limiter does.
func Subject(address string) (netip.Prefix, bool) {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return netip.Prefix{}, false
	}
	return identity.ClientNetwork(ip, identity.ClientIPv6Bits), true
}

func (l *Limiter) spend(r *http.Request) time.Duration {
	address, err := l.client(r)
	if err != nil {
		return 0
	}
	subject, ok := Subject(address)
	if !ok {
		return 0
	}
	return l.Spend(subject)
}
