package adapters

import (
	"container/list"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
)

// AuthEntry holds verified non-secret workspace and key state for short-TTL caching.
type AuthEntry struct {
	Key            domain.KeyMetadata
	Verifier       string
	Plan           domain.Plan
	WorkspaceState string
	TermStart      time.Time
	TermEnd        time.Time
	CallsUsed      int64
	expiresAt      time.Time
}

// AuthCache bounds short-TTL key metadata caching (<= 30 s) with immediate
// local invalidation on revoke, rotation or workspace suspension (BR-API-005).
type AuthCache struct {
	mu         sync.Mutex
	entries    map[string]*list.Element
	order      *list.List
	maxEntries int
	ttl        time.Duration
	now        func() time.Time
}

type authCacheItem struct {
	keyID string
	entry AuthEntry
}

func NewAuthCache(maxEntries int, ttl time.Duration, now func() time.Time) *AuthCache {
	if now == nil {
		now = time.Now
	}
	if ttl <= 0 {
		ttl = 20 * time.Second
	}
	if ttl > 30*time.Second {
		ttl = 30 * time.Second
	}
	if maxEntries <= 0 {
		maxEntries = 1024
	}
	return &AuthCache{
		entries:    make(map[string]*list.Element),
		order:      list.New(),
		maxEntries: maxEntries,
		ttl:        ttl,
		now:        now,
	}
}

func (c *AuthCache) Get(keyID string) (AuthEntry, bool) {
	if c == nil || c.maxEntries <= 0 {
		return AuthEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[keyID]
	if !ok {
		return AuthEntry{}, false
	}
	item := el.Value.(*authCacheItem)
	if !c.now().Before(item.entry.expiresAt) {
		c.remove(el)
		return AuthEntry{}, false
	}
	c.order.MoveToFront(el)
	return item.entry, true
}

func (c *AuthCache) Put(keyID string, entry AuthEntry) {
	if c == nil || c.maxEntries <= 0 {
		return
	}
	entry.expiresAt = c.now().Add(c.ttl)
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[keyID]; ok {
		c.remove(el)
	}
	el := c.order.PushFront(&authCacheItem{keyID: keyID, entry: entry})
	c.entries[keyID] = el
	for len(c.entries) > c.maxEntries && c.order.Len() > 0 {
		c.remove(c.order.Back())
	}
}

func (c *AuthCache) InvalidateKey(keyID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[keyID]; ok {
		c.remove(el)
	}
}

func (c *AuthCache) InvalidateWorkspace(workspaceID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for el := c.order.Front(); el != nil; {
		next := el.Next()
		if el.Value.(*authCacheItem).entry.Key.WorkspaceID == workspaceID {
			c.remove(el)
		}
		el = next
	}
}

// AddLocalUsage atomically bumps cached monthly usage so hard caps react before
// the next cache refresh without needing a global FOR UPDATE lock.
func (c *AuthCache) AddLocalUsage(keyID string, delta int64) int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[keyID]; ok {
		item := el.Value.(*authCacheItem)
		item.entry.CallsUsed += delta
		return item.entry.CallsUsed
	}
	return 0
}

func (c *AuthCache) remove(el *list.Element) {
	if el == nil {
		return
	}
	item := el.Value.(*authCacheItem)
	c.order.Remove(el)
	delete(c.entries, item.keyID)
}

// TokenBucket implements bounded per-family request-rate limiting in memory.
type TokenBucket struct {
	mu      sync.Mutex
	buckets map[string]*bucketState
	maxKeys int
	now     func() time.Time
}

type bucketState struct {
	tokens   float64
	lastRef  time.Time
	lastSeen time.Time
}

func NewTokenBucket(maxKeys int, now func() time.Time) *TokenBucket {
	if now == nil {
		now = time.Now
	}
	if maxKeys <= 0 {
		maxKeys = 4096
	}
	return &TokenBucket{
		buckets: make(map[string]*bucketState),
		maxKeys: maxKeys,
		now:     now,
	}
}

// RateDecision reports remaining tokens and reset seconds for IETF RateLimit headers.
type RateDecision struct {
	Allowed   bool
	Limit     int
	Remaining int
	ResetSec  int
	RetrySec  int
}

func (b *TokenBucket) Allow(id string, perMin, burst int) RateDecision {
	if perMin <= 0 {
		perMin = 10
	}
	if burst <= 0 {
		burst = 1
	}
	ratePerSec := float64(perMin) / 60.0
	now := b.now()

	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.buckets[id]
	if !ok {
		if len(b.buckets) >= b.maxKeys {
			cutoff := now.Add(-5 * time.Minute)
			for k, v := range b.buckets {
				if v.lastSeen.Before(cutoff) {
					delete(b.buckets, k)
				}
			}
		}
		if len(b.buckets) >= b.maxKeys {
			// Every slot is active. Starting over costs each caller at most
			// one fresh burst; refusing would lock new callers out and scan
			// the whole table again on every request.
			clear(b.buckets)
		}
		st = &bucketState{tokens: float64(burst), lastRef: now, lastSeen: now}
		b.buckets[id] = st
	}
	elapsed := now.Sub(st.lastRef).Seconds()
	if elapsed > 0 {
		st.tokens = min(float64(burst), st.tokens+elapsed*ratePerSec)
		st.lastRef = now
	}
	st.lastSeen = now
	if st.tokens >= 1.0 {
		st.tokens -= 1.0
		missing := float64(burst) - st.tokens
		reset := int(missing/ratePerSec) + 1
		if reset < 1 {
			reset = 1
		}
		return RateDecision{
			Allowed:   true,
			Limit:     perMin,
			Remaining: int(st.tokens),
			ResetSec:  reset,
		}
	}
	wait := int((1.0-st.tokens)/ratePerSec) + 1
	if wait < 1 {
		wait = 1
	}
	return RateDecision{
		Allowed:   false,
		Limit:     perMin,
		Remaining: 0,
		ResetSec:  wait,
		RetrySec:  wait,
	}
}
