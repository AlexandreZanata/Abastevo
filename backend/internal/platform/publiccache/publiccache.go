// Package publiccache is a small in-process shared cache for anonymous public
// reads (B-BR-009, docs/operations/edge-cache.md). It follows shared HTTP
// cache semantics: only responses the origin already marks `public` with a
// positive max-age are kept, replays carry Age so no reader sees data older
// than the origin allowed, and identical concurrent misses run once. A Rule
// names the few paths that go beyond that inside this process.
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

// Rule says how the answers of one path may be shared. The zero Rule shares
// nothing.
type Rule struct {
	// Shared keeps answers that the origin marks public.
	Shared bool
	// Young lets a reader who asks for a new representation, as installed apps
	// always do, take an answer of at most this age, or the running read. Such
	// a reader never gets an answer from before this process's last write.
	Young time.Duration
	// Lifetime keeps answers of a path that is the same for everybody although
	// its headers forbid storing: only this process holds them, every reader
	// may take them and the next write ends them all. Never set it for a path
	// whose answer depends on who asks.
	Lifetime time.Duration
}

// Cache retains public responses within a byte budget.
type Cache struct {
	mu       sync.Mutex
	entries  map[string]*list.Element
	order    *list.List
	inflight map[string]*flight
	bytes    int
	maxBytes int
	maxTTL   time.Duration
	rule     func(path string) Rule
	now      func() time.Time
	// writes counts the changes this process has accepted.
	writes uint64
	// Observe, when set before the first request, learns how each cacheable
	// read ended: "hit" from memory, "joined" with a running read, or "miss"
	// when it ran the handler.
	Observe func(outcome string)
	// Unseen, when set before the first request, names the writes that change
	// nothing a shared reader sees. Every other write ends the young answers.
	Unseen func(path string) bool
}

type entry struct {
	key        string
	pattern    string
	header     http.Header
	valueCount int
	public     bool
	etag       string
	body       []byte
	stored     time.Time
	expires    time.Time
	writes     uint64
}

func (e *entry) size() int { return cap(e.body) + len(e.key) + entryOverhead }

// flight is one running miss and the readers who wait for it. Its context
// ends with the first reader's deadline, or when nobody wants the answer.
type flight struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	settled sync.Once
	readers int
	writes  uint64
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
// max-age and rule selects the paths that may be shared.
func New(maxBytes int, maxTTL time.Duration, rule func(path string) Rule, now func() time.Time) *Cache {
	if now == nil {
		now = time.Now
	}
	return &Cache{
		entries: map[string]*list.Element{}, order: list.New(), inflight: map[string]*flight{},
		maxBytes: maxBytes, maxTTL: maxTTL, rule: rule, now: now,
	}
}

// Middleware answers fresh shared reads from memory.
func (c *Cache) Middleware(next http.Handler) http.Handler {
	if c == nil || c.maxBytes <= 0 || c.maxTTL <= 0 || c.rule == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
		case http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		default:
			if c.Unseen != nil && c.Unseen(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			c.write(w, r, next)
			return
		}
		// Avoid joining path and query into a second string for private
		// reads, positions, credentials or already oversized queries.
		rule := c.rule(r.URL.Path)
		if !rule.Shared && rule.Lifetime <= 0 || len(r.URL.RawQuery) > maxKeyBytes || !neutral(r.Header) {
			next.ServeHTTP(w, r)
			return
		}
		key := r.URL.RequestURI()
		if len(key) > maxKeyBytes {
			next.ServeHTTP(w, r)
			return
		}
		young := rule.Lifetime
		if young <= 0 && refresh(r.Header) {
			if young = rule.Young; young <= 0 {
				c.observe("miss")
				c.fill(w, r, next, key, rule, nil)
				return
			}
		}
		for {
			hit, shared, lead := c.lookup(r, key, young)
			if hit != nil {
				c.observe("hit")
				c.replay(w, r, hit)
				return
			}
			if lead {
				c.observe("miss")
				c.lead(w, r, next, key, rule, shared)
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
				c.observe("joined")
				c.replay(w, r, shared.entry)
				return
			case shared.failure != nil:
				c.observe("joined")
				if shared.failure.retryAfter != "" {
					w.Header().Set("Retry-After", shared.failure.retryAfter)
				}
				httpapi.WriteError(w, r, shared.failure.status, shared.failure.code, shared.failure.message, nil)
				return
			case shared.private:
				c.observe("miss")
				next.ServeHTTP(w, r)
				return
			}
			// The reader who ran it crashed: one of those left takes over.
		}
	})
}

func (c *Cache) observe(outcome string) {
	if c.Observe != nil {
		c.Observe(outcome)
	}
}

// lookup finds a kept or running answer, or makes the caller lead a new read.
// young > 0 is a reader who wants nothing older than that or than the last
// write.
func (c *Cache) lookup(r *http.Request, key string, young time.Duration) (hit *entry, shared *flight, lead bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if hit := c.fresh(key); hit != nil && (young <= 0 || hit.writes == c.writes && c.now().Sub(hit.stored) <= young) {
		return hit, nil, false
	}
	if running, ok := c.inflight[key]; ok && running.ctx.Err() == nil && (young <= 0 || running.writes == c.writes) {
		running.readers++
		return nil, running, false
	}
	shared = &flight{done: make(chan struct{}), readers: 1, writes: c.writes}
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
func (c *Cache) lead(w http.ResponseWriter, r *http.Request, next http.Handler, key string, rule Rule, shared *flight) {
	stop := context.AfterFunc(r.Context(), func() { c.leave(shared) })
	defer func() {
		stop()
		c.settle(key, shared)
		shared.cancel()
	}()
	c.fill(w, r.WithContext(shared.ctx), next, key, rule, shared)
}

// settle tells the readers who wait how the read ended. From here on nobody
// joins it: the leading reader may still take long to receive the answer.
func (c *Cache) settle(key string, shared *flight) {
	shared.settled.Do(func() {
		c.mu.Lock()
		if c.inflight[key] == shared {
			delete(c.inflight, key)
		}
		c.mu.Unlock()
		close(shared.done)
	})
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
		if old.Value.(*entry).stored.After(e.stored) {
			return
		}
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
func (c *Cache) fill(w http.ResponseWriter, r *http.Request, next http.Handler, key string, rule Rule, shared *flight) {
	if shared == nil {
		shared = &flight{done: make(chan struct{})}
	}
	c.mu.Lock()
	started, writes := c.now(), c.writes
	c.mu.Unlock()
	full := r.Clone(r.Context())
	full.Header.Del("If-None-Match")
	rec := &recorder{ResponseWriter: w, header: http.Header{}, streams: func() {
		shared.private = true
		c.settle(key, shared)
	}}
	next.ServeHTTP(rec, full)
	if rec.passthrough {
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
	if ttl := c.keepFor(rule, rec); ttl > 0 {
		pattern := ""
		if rctx := chi.RouteContext(r.Context()); rctx != nil {
			pattern = rctx.RoutePattern()
		}
		// recorder.Write already copied the handler's bytes. Retain that
		// buffer unless incremental writes left too much spare capacity.
		// The byte budget charges the entire retained backing array.
		body := rec.body.Bytes()
		if cap(body)-len(body) > len(body)/4 {
			body = bytes.Clone(body)
		}
		shared.entry = &entry{
			key: key, pattern: pattern, header: rec.header.Clone(), body: body,
			valueCount: headerValues(rec.header), public: isPublic(rec.header), etag: rec.header.Get("ETag"),
			stored: started, expires: started.Add(ttl), writes: writes,
		}
		c.put(shared.entry)
	} else if shared.failure = failed(rec); shared.failure == nil {
		shared.private = true
	}
	c.settle(key, shared)
	if e := shared.entry; e != nil {
		copyValues(w.Header(), e.header, e.valueCount)
	} else {
		copyHeader(w.Header(), rec.header)
	}
	if rec.status == http.StatusOK && isPublic(rec.header) && matches(r, rec.header) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body.Bytes())
}

// write runs a request that may change what readers see. The change counts
// before the first byte of its answer leaves, so the writer's next read
// cannot be older.
func (c *Cache) write(w http.ResponseWriter, r *http.Request, next http.Handler) {
	writer := &changeRecorder{ResponseWriter: w, changed: c.changed}
	defer func() {
		if !writer.refused {
			c.changed()
		}
	}()
	next.ServeHTTP(writer, r)
}

func (c *Cache) changed() {
	c.mu.Lock()
	c.writes++
	c.mu.Unlock()
}

// changeRecorder reports the answer of a write unless the request was refused
// (4xx). A 5xx may follow a committed change, so it counts.
type changeRecorder struct {
	http.ResponseWriter
	changed func()
	started bool
	refused bool
}

func (w *changeRecorder) WriteHeader(status int) {
	if !w.started && status >= http.StatusOK {
		w.started = true
		if w.refused = status >= http.StatusBadRequest && status < http.StatusInternalServerError; !w.refused {
			w.changed()
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *changeRecorder) Write(p []byte) (int, error) {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap keeps http.ResponseController working behind the recorder.
func (w *changeRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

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
	copyValues(w.Header(), e.header, e.valueCount)
	if e.public {
		w.Header().Set("Age", strconv.Itoa(int(math.Ceil(max(0, c.now().Sub(e.stored).Seconds())))))
	}
	if e.public && e.etag != "" && httpapi.IfNoneMatch(r, e.etag) {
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
	copyValues(dst, src, headerValues(src))
}

func headerValues(src http.Header) int {
	count := 0
	for _, values := range src {
		count += len(values)
	}
	return count
}

func copyValues(dst, src http.Header, count int) {
	// Give the reader its own values while keeping existing response
	// headers. Limit capacity so appending to one cannot change another.
	storage := make([]string, count)
	for name, values := range src {
		if len(values) == 0 {
			dst[name] = nil
			continue
		}
		n := copy(storage, values)
		dst[name] = storage[:n:n]
		storage = storage[n:]
	}
}

func isPublic(header http.Header) bool {
	return strings.HasPrefix(header.Get("Cache-Control"), "public,")
}

// keepFor returns how long an answer may stay, zero when it may not.
func (c *Cache) keepFor(rule Rule, rec *recorder) time.Duration {
	if rec.status != http.StatusOK || rec.header.Get("Set-Cookie") != "" || rec.header.Get("Vary") != "" {
		return 0
	}
	if rule.Lifetime > 0 {
		return min(rule.Lifetime, c.maxTTL)
	}
	return sharedFor(rec.header, c.maxTTL)
}

// sharedFor returns how long the origin lets a response be shared.
func sharedFor(header http.Header, limit time.Duration) time.Duration {
	control := header.Get("Cache-Control")
	if !isPublic(header) {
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
	streams     func() // called once, before a larger response streams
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
	r.streams()
	copyHeader(r.ResponseWriter.Header(), r.header)
	r.ResponseWriter.WriteHeader(r.status)
	if _, err := r.ResponseWriter.Write(r.body.Bytes()); err != nil {
		return 0, err
	}
	return r.ResponseWriter.Write(p)
}
