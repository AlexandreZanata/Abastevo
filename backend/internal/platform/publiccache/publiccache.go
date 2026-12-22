// Package publiccache is a small in-process shared cache for anonymous public
// reads (B-BR-009, docs/operations/edge-cache.md). It follows shared HTTP
// cache semantics: only responses the origin already marks `public` with a
// positive max-age are kept, replays carry Age so no reader sees data older
// than the origin allowed, and identical concurrent misses run once.
//
// The request side is an allowlist. A request carrying any header that is not
// known to be neutral (a signature, a session, a range) is never answered from
// here, so a new kind of credential stays uncached by default.
package publiccache

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

const (
	// maxEntryBytes keeps one large body from evicting the working set.
	maxEntryBytes = 256 << 10
	// entryOverhead approximates the bookkeeping of one retained response.
	entryOverhead = 1 << 10
	maxKeyBytes   = 1 << 10
)

// Cache retains public responses within a byte budget.
type Cache struct {
	mu       sync.Mutex
	entries  map[string]*list.Element
	order    *list.List
	inflight map[string]*flight
	bytes    int
	maxBytes int
	maxTTL   time.Duration
	allow    func(path string) bool
	now      func() time.Time
}

type entry struct {
	key     string
	pattern string
	header  http.Header
	body    []byte
	stored  time.Time
	expires time.Time
}

func (e *entry) size() int { return len(e.body) + len(e.key) + entryOverhead }

// flight is one running miss and the readers who wait for it. Its context
// ends with the first reader's deadline, or when nobody wants the answer.
type flight struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	readers int
	// One of these is set before done closes; none after a panic.
	entry   *entry
	failure *failure
	private bool // the answer may not be shared
}

type failure struct {
	status     int
	code       string
	message    string
	retryAfter string
}

// New bounds the cache. maxBytes <= 0 disables it. maxTTL caps the origin's
// max-age and allow selects the paths that may be shared.
func New(maxBytes int, maxTTL time.Duration, allow func(path string) bool, now func() time.Time) *Cache {
	if now == nil {
		now = time.Now
	}
	return &Cache{
		entries: map[string]*list.Element{}, order: list.New(), inflight: map[string]*flight{},
		maxBytes: maxBytes, maxTTL: maxTTL, allow: allow, now: now,
	}
}

// Middleware answers fresh shared reads from memory.
func (c *Cache) Middleware(next http.Handler) http.Handler {
	if c == nil || c.maxBytes <= 0 || c.maxTTL <= 0 || c.allow == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.RequestURI()
		if r.Method != http.MethodGet || len(key) > maxKeyBytes || !c.allow(r.URL.Path) || !neutral(r.Header) {
			next.ServeHTTP(w, r)
			return
		}
		if refresh(r.Header) {
			c.fill(w, r, next, key, nil)
			return
		}
		for {
			hit, shared, lead := c.lookup(r, key)
			if hit != nil {
				c.replay(w, r, hit)
				return
			}
			if lead {
				c.lead(w, r, next, key, shared)
				return
			}
			select {
			case <-shared.done:
			case <-r.Context().Done():
				c.leave(shared)
				return
			}
			switch {
			case shared.entry != nil:
				c.replay(w, r, shared.entry)
				return
			case shared.failure != nil:
				if shared.failure.retryAfter != "" {
					w.Header().Set("Retry-After", shared.failure.retryAfter)
				}
				httpapi.WriteError(w, r, shared.failure.status, shared.failure.code, shared.failure.message, nil)
				return
			case shared.private:
				next.ServeHTTP(w, r)
				return
			}
			// The reader who ran it crashed: one of those left takes over.
		}
	})
}

func (c *Cache) lookup(r *http.Request, key string) (hit *entry, shared *flight, lead bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if hit := c.fresh(key); hit != nil {
		return hit, nil, false
	}
	if running, ok := c.inflight[key]; ok && running.ctx.Err() == nil {
		running.readers++
		return nil, running, false
	}
	shared = &flight{done: make(chan struct{}), readers: 1}
	ctx := context.WithoutCancel(r.Context())
	if deadline, ok := r.Context().Deadline(); ok {
		shared.ctx, shared.cancel = context.WithDeadline(ctx, deadline)
	} else {
		shared.ctx, shared.cancel = context.WithCancel(ctx)
	}
	c.inflight[key] = shared
	return nil, shared, true
}

// lead runs the handler for everybody who waits. The leading reader may leave
// without ending it for the others.
func (c *Cache) lead(w http.ResponseWriter, r *http.Request, next http.Handler, key string, shared *flight) {
	stop := context.AfterFunc(r.Context(), func() { c.leave(shared) })
	defer func() {
		stop()
		c.mu.Lock()
		if c.inflight[key] == shared {
			delete(c.inflight, key)
		}
		c.mu.Unlock()
		close(shared.done)
		shared.cancel()
	}()
	c.fill(w, r.WithContext(shared.ctx), next, key, shared)
}

func (c *Cache) leave(shared *flight) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if shared.readers--; shared.readers == 0 {
		shared.cancel()
	}
}

func (c *Cache) fresh(key string) *entry {
	element, ok := c.entries[key]
	if !ok {
		return nil
	}
	e := element.Value.(*entry)
	if !c.now().Before(e.expires) {
		c.remove(element)
		return nil
	}
	c.order.MoveToFront(element)
	return e
}

func (c *Cache) put(e *entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.entries[e.key]; ok {
		c.remove(old)
	}
	if e.size() > c.maxBytes {
		return
	}
	c.entries[e.key] = c.order.PushFront(e)
	c.bytes += e.size()
	for c.bytes > c.maxBytes {
		c.remove(c.order.Back())
	}
}

func (c *Cache) remove(element *list.Element) {
	e := element.Value.(*entry)
	c.order.Remove(element)
	delete(c.entries, e.key)
	c.bytes -= e.size()
}

// fill runs the handler for the complete representation, keeps it when the
// origin shares it, and answers the caller's own condition. shared, when not
// nil, receives the outcome for the readers who wait.
func (c *Cache) fill(w http.ResponseWriter, r *http.Request, next http.Handler, key string, shared *flight) {
	if shared == nil {
		shared = &flight{}
	}
	started := c.now()
	full := r.Clone(r.Context())
	full.Header.Del("If-None-Match")
	rec := &recorder{ResponseWriter: w, header: http.Header{}}
	next.ServeHTTP(rec, full)
	if rec.passthrough {
		shared.private = true
		return
	}
	if rec.status == 0 {
		if r.Context().Err() != nil {
			// The handler gave up in silence, so this is not an empty success.
			shared.failure = &failure{status: http.StatusServiceUnavailable, code: "request.timeout",
				message: "the server took too long, try again shortly", retryAfter: "5"}
			return
		}
		rec.status = http.StatusOK
	}
	if ttl := sharedFor(rec.status, rec.header, c.maxTTL); ttl > 0 {
		pattern := ""
		if rctx := chi.RouteContext(r.Context()); rctx != nil {
			pattern = rctx.RoutePattern()
		}
		shared.entry = &entry{
			key: key, pattern: pattern, header: rec.header.Clone(), body: bytes.Clone(rec.body.Bytes()),
			stored: started, expires: started.Add(ttl),
		}
		c.put(shared.entry)
	} else if shared.failure = failed(rec); shared.failure == nil {
		shared.private = true
	}
	copyHeader(w.Header(), rec.header)
	if rec.status == http.StatusOK && strings.HasPrefix(rec.header.Get("Cache-Control"), "public,") && matches(r, rec.header) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body.Bytes())
}

// failed reads the error of an answer that every waiting reader would get too.
// Refusals of one client (4xx) are not among them.
func failed(rec *recorder) *failure {
	if rec.status < http.StatusInternalServerError {
		return nil
	}
	f := &failure{status: rec.status, code: "internal", message: "internal server error", retryAfter: rec.header.Get("Retry-After")}
	var envelope struct {
		Error struct{ Code, Message string }
	}
	if json.Unmarshal(rec.body.Bytes(), &envelope) == nil && envelope.Error.Code != "" {
		f.code, f.message = envelope.Error.Code, envelope.Error.Message
	}
	return f
}

func (c *Cache) replay(w http.ResponseWriter, r *http.Request, e *entry) {
	// Metrics and access logs read the matched template after the handler.
	if rctx := chi.RouteContext(r.Context()); rctx != nil && e.pattern != "" {
		rctx.RoutePatterns = append(rctx.RoutePatterns[:0], e.pattern)
	}
	copyHeader(w.Header(), e.header)
	w.Header().Set("Age", strconv.Itoa(int(math.Ceil(max(0, c.now().Sub(e.stored).Seconds())))))
	if matches(r, e.header) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(e.body)
}

func matches(r *http.Request, header http.Header) bool {
	etag := header.Get("ETag")
	return etag != "" && httpapi.IfNoneMatch(r, etag)
}

func copyHeader(dst, src http.Header) {
	for name, values := range src {
		dst[name] = append([]string(nil), values...)
	}
}

// sharedFor returns how long a response may be shared, zero when it may not.
func sharedFor(status int, header http.Header, limit time.Duration) time.Duration {
	control := header.Get("Cache-Control")
	if status != http.StatusOK || !strings.HasPrefix(control, "public,") || header.Get("Set-Cookie") != "" || header.Get("Vary") != "" {
		return 0
	}
	for _, directive := range strings.Split(control, ",") {
		if raw, ok := strings.CutPrefix(strings.TrimSpace(directive), "max-age="); ok {
			seconds, err := strconv.Atoi(raw)
			if err != nil || seconds <= 0 {
				return 0
			}
			return min(time.Duration(seconds)*time.Second, limit)
		}
	}
	return 0
}

var neutralHeaders = map[string]bool{
	"Accept": true, "Accept-Encoding": true, "Accept-Language": true, "Cache-Control": true, "Cdn-Loop": true,
	"Connection": true, "Content-Length": true, "Dnt": true, "If-None-Match": true, "Pragma": true, "Priority": true,
	"Referer": true, "Te": true, "Traceparent": true, "Upgrade-Insecure-Requests": true, "User-Agent": true,
	"Via": true, "X-Forwarded-For": true, "X-Forwarded-Host": true, "X-Forwarded-Proto": true, "X-Real-Ip": true,
	"X-Request-Id": true,
}

func neutral(header http.Header) bool {
	for name := range header {
		if !neutralHeaders[name] && !strings.HasPrefix(name, "Sec-") && !strings.HasPrefix(name, "Cf-") {
			return false
		}
	}
	return true
}

// refresh reports a reader that asked for a new representation.
func refresh(header http.Header) bool {
	control := strings.ToLower(header.Get("Cache-Control"))
	return strings.Contains(control, "no-cache") || strings.Contains(control, "no-store") ||
		strings.Contains(control, "max-age=0") || strings.EqualFold(header.Get("Pragma"), "no-cache")
}

// recorder holds a response until it is known to fit; a larger one streams
// straight through and is never retained.
type recorder struct {
	http.ResponseWriter
	header      http.Header
	body        bytes.Buffer
	status      int
	passthrough bool
}

func (r *recorder) Header() http.Header {
	if r.passthrough {
		return r.ResponseWriter.Header()
	}
	return r.header
}

func (r *recorder) WriteHeader(status int) {
	if r.passthrough || r.status != 0 {
		return
	}
	r.status = status
}

func (r *recorder) Write(p []byte) (int, error) {
	if r.passthrough {
		return r.ResponseWriter.Write(p)
	}
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.body.Len()+len(p) <= maxEntryBytes {
		return r.body.Write(p)
	}
	r.passthrough = true
	copyHeader(r.ResponseWriter.Header(), r.header)
	r.ResponseWriter.WriteHeader(r.status)
	if _, err := r.ResponseWriter.Write(r.body.Bytes()); err != nil {
		return 0, err
	}
	return r.ResponseWriter.Write(p)
}
