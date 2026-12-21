package adapters

import (
	"container/list"
	"crypto/sha256"
	"fmt"
	"sync"
	"time"
)

type cachedPayload struct {
	key       string
	body      []byte
	etag      string
	expiresAt time.Time
}

// ResponseCache is a bounded byte- and entry-capped in-process LRU cache for
// deterministic read payloads. Keys must embed the current ANP revision and
// rights status so withdrawals or updates never serve stale responses.
type ResponseCache struct {
	mu         sync.Mutex
	entries    map[string]*list.Element
	order      *list.List
	maxEntries int
	maxBytes   int
	bytes      int
	ttl        time.Duration
	now        func() time.Time
}

func NewResponseCache(maxEntries, maxBytes int, ttl time.Duration, now func() time.Time) *ResponseCache {
	if now == nil {
		now = time.Now
	}
	if ttl <= 0 {
		ttl = 2 * time.Minute
	}
	if maxBytes <= 0 {
		maxBytes = 32 << 20 // 32 MiB bounded cap for 768 MiB GOMEMLIMIT pods
	}
	return &ResponseCache{
		entries:    make(map[string]*list.Element),
		order:      list.New(),
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		ttl:        ttl,
		now:        now,
	}
}

func (c *ResponseCache) Get(key string) ([]byte, string, bool) {
	if c == nil || c.maxEntries <= 0 {
		return nil, "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return nil, "", false
	}
	item := el.Value.(*cachedPayload)
	if !c.now().Before(item.expiresAt) {
		c.remove(el)
		return nil, "", false
	}
	c.order.MoveToFront(el)
	out := make([]byte, len(item.body))
	copy(out, item.body)
	return out, item.etag, true
}

func (c *ResponseCache) Put(key string, body []byte) string {
	sum := sha256.Sum256(body)
	etag := fmt.Sprintf(`W/"%x"`, sum)
	if c == nil || c.maxEntries <= 0 || len(body) > c.maxBytes/4 {
		return etag
	}
	cp := make([]byte, len(body))
	copy(cp, body)
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		c.remove(el)
	}
	el := c.order.PushFront(&cachedPayload{
		key:       key,
		body:      cp,
		etag:      etag,
		expiresAt: c.now().Add(c.ttl),
	})
	c.entries[key] = el
	c.bytes += len(cp)
	for (len(c.entries) > c.maxEntries || c.bytes > c.maxBytes) && c.order.Len() > 0 {
		c.remove(c.order.Back())
	}
	return etag
}

func (c *ResponseCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*list.Element)
	c.order.Init()
	c.bytes = 0
}

func (c *ResponseCache) remove(el *list.Element) {
	if el == nil {
		return
	}
	item := el.Value.(*cachedPayload)
	c.order.Remove(el)
	delete(c.entries, item.key)
	c.bytes -= len(item.body)
}
