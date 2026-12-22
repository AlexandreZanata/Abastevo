package publiccache

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type fixture struct {
	cache   *Cache
	router  chi.Router
	calls   atomic.Int64
	now     time.Time
	pattern string
	control string
	status  int
	header  map[string]string
	body    func(call int64) string
	hold    chan struct{}
	rule    Rule
}

func newFixture(t *testing.T, maxBytes int) *fixture {
	t.Helper()
	f := &fixture{rule: Rule{Shared: true}, now: time.Unix(1_800_000_000, 0), control: "public, max-age=60", status: http.StatusOK,
		body: func(call int64) string { return fmt.Sprintf(`{"call":%d}`, call) }}
	f.cache = New(maxBytes, 15*time.Second, func(p string) Rule {
		if strings.HasPrefix(p, "/v1/stations") {
			return f.rule
		}
		return Rule{}
	}, func() time.Time { return f.now })
	f.router = chi.NewRouter()
	f.router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			f.pattern = chi.RouteContext(r.Context()).RoutePattern()
		})
	}, f.cache.Middleware)
	handler := func(w http.ResponseWriter, r *http.Request) {
		call := f.calls.Add(1)
		if f.hold != nil {
			<-f.hold
		}
		for name, value := range f.header {
			w.Header().Set(name, value)
		}
		httpapi.WriteJSON(w, r, f.status, f.control, []byte(f.body(call)))
	}
	f.router.Get("/v1/stations/{id}", handler)
	f.router.Get("/v1/private", handler)
	f.router.Post("/v1/changes", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(f.status) })
	return f
}

func (f *fixture) get(path string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for name, value := range header {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func TestFreshPublicReadIsSharedWithItsAge(t *testing.T) {
	f := newFixture(t, 1<<20)
	first := f.get("/v1/stations/a", nil)
	f.now = f.now.Add(9 * time.Second)
	second := f.get("/v1/stations/a", nil)
	if f.calls.Load() != 1 || second.Body.String() != first.Body.String() || second.Header().Get("ETag") != first.Header().Get("ETag") {
		t.Fatalf("calls=%d body=%q", f.calls.Load(), second.Body)
	}
	if first.Header().Get("Age") != "" || second.Header().Get("Age") != "9" || second.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("headers: %v", second.Header())
	}
	if f.pattern != "/v1/stations/{id}" {
		t.Fatalf("a hit lost its route template: %q", f.pattern)
	}
	f.now = f.now.Add(6 * time.Second)
	if third := f.get("/v1/stations/a", nil); f.calls.Load() != 2 || third.Body.String() == first.Body.String() {
		t.Fatal("entry outlived its cap")
	}
	if f.get("/v1/stations/a?x=1", nil); f.calls.Load() != 3 {
		t.Fatal("another URL shared an entry")
	}
}

func TestConditionalReadsAnswerWithoutABody(t *testing.T) {
	f := newFixture(t, 1<<20)
	etag := httpapi.ETag([]byte(`{"call":1}`))
	for name, want := range map[string]int64{"miss": 1, "hit": 1} {
		w := f.get("/v1/stations/a", map[string]string{"If-None-Match": etag})
		if w.Code != http.StatusNotModified || w.Body.Len() != 0 || f.calls.Load() != want {
			t.Fatalf("%s: status=%d body=%q calls=%d", name, w.Code, w.Body, f.calls.Load())
		}
	}
	if w := f.get("/v1/stations/a", nil); w.Code != http.StatusOK || w.Body.String() != `{"call":1}` {
		t.Fatalf("the conditional miss did not keep the full body: %d %q", w.Code, w.Body)
	}
}

func TestIdentifiedOrRefreshingReadersReachTheOrigin(t *testing.T) {
	for _, header := range []map[string]string{
		{"Authorization": "x"}, {"Cookie": "a=b"}, {"Signature": "x"}, {"X-Installation-Id": "x"},
		{"Origin": "https://abastevo.com.br"}, {"Range": "bytes=0-1"}, {"X-Unknown": "x"},
		{"Cache-Control": "no-cache"}, {"Cache-Control": "max-age=0"}, {"Pragma": "no-cache"},
	} {
		f := newFixture(t, 1<<20)
		f.get("/v1/stations/a", nil)
		if w := f.get("/v1/stations/a", header); f.calls.Load() != 2 || w.Header().Get("Age") != "" {
			t.Fatalf("%v was answered from the shared cache", header)
		}
	}
}

// Installed apps send no-cache on every read of a screen; on routes with a
// Young rule they share an answer of a few seconds.
func TestARefreshingReaderTakesAYoungAnswer(t *testing.T) {
	for _, header := range []map[string]string{{"Cache-Control": "no-cache"}, {"Cache-Control": "no-store"}, {"Cache-Control": "max-age=0"}, {"Pragma": "no-cache"}} {
		f := newFixture(t, 1<<20)
		f.rule.Young = 5 * time.Second
		for range 100 {
			f.get("/v1/stations/a", header)
		}
		if f.calls.Load() != 1 {
			t.Fatalf("%v: 100 reads of one screen cost %d origin calls", header, f.calls.Load())
		}
		f.now = f.now.Add(5 * time.Second)
		if w := f.get("/v1/stations/a", header); f.calls.Load() != 1 || w.Header().Get("Age") != "5" || w.Header().Get("Cache-Control") != "public, max-age=60" {
			t.Fatalf("calls=%d %v", f.calls.Load(), w.Header())
		}
		f.now = f.now.Add(time.Second)
		if f.get("/v1/stations/a", header); f.calls.Load() != 2 {
			t.Fatal("a refreshing reader got an answer older than the rule")
		}
		if f.get("/v1/stations/a", map[string]string{"Cookie": "a=b", "Cache-Control": "no-cache"}); f.calls.Load() != 3 {
			t.Fatal("an identified reader was answered from memory")
		}
	}
}

func TestARefreshingReaderNeverMissesAWrite(t *testing.T) {
	app := map[string]string{"Cache-Control": "no-cache"}
	for status, dropped := range map[int]bool{200: true, 201: true, 204: true, 303: true, 500: true, 400: false, 401: false, 429: false} {
		f := newFixture(t, 1<<20)
		f.rule.Young = 5 * time.Second
		f.get("/v1/stations/a", app)
		f.status = status
		f.router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/changes", nil))
		f.status = http.StatusOK
		f.get("/v1/stations/a", app)
		if got := f.calls.Load() == 2; got != dropped {
			t.Fatalf("a write that answered %d dropped the young answers: %v", status, got)
		}
	}
}

// Counting a visit is a write of the protocol that no reader can see. Were it a
// change, every page view of the site would end the answers of all boards.
func TestAWriteThatShowsNothingKeepsTheAnswers(t *testing.T) {
	f := newFixture(t, 1<<20)
	f.rule, f.control = Rule{Lifetime: 5 * time.Second}, "private, no-store"
	f.cache.Unseen = func(path string) bool { return path == "/v1/visits" }
	f.router.Post("/v1/visits", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	post := func(path string) {
		w := httptest.NewRecorder()
		if f.router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil)); w.Code >= http.StatusMultipleChoices {
			t.Fatalf("%s answered %d", path, w.Code)
		}
	}
	for range 3 {
		f.get("/v1/stations/a", nil)
		post("/v1/visits")
	}
	if f.calls.Load() != 1 {
		t.Fatalf("a counted visit ended the answer: %d reads of the origin", f.calls.Load())
	}
	post("/v1/changes")
	if f.get("/v1/stations/a", nil); f.calls.Load() != 2 {
		t.Fatal("a change no longer ends the answer")
	}
}

func TestAReadFromBeforeAWriteIsNotJoined(t *testing.T) {
	for name, rule := range map[string]Rule{"young": {Shared: true, Young: 5 * time.Second}, "process": {Lifetime: 5 * time.Second}} {
		t.Run(name, func(t *testing.T) { readsAroundAWrite(t, rule) })
	}
}

func readsAroundAWrite(t *testing.T, rule Rule) {
	c := New(1<<20, time.Minute, func(string) Rule { return rule }, nil)
	var calls atomic.Int64
	hold := make(chan struct{})
	handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			return
		}
		call := calls.Add(1)
		<-hold
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(fmt.Sprint(call)))
	}))
	read := func(into chan string) {
		r := httptest.NewRequest(http.MethodGet, "/v1/a", nil)
		r.Header.Set("Cache-Control", "no-cache")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		into <- w.Body.String()
	}
	started := func(want int64) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); calls.Load() != want; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("origin calls: %d, want %d", calls.Load(), want)
			}
		}
	}
	before, after := make(chan string, 1), make(chan string, 1)
	go read(before)
	started(1)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/changes", nil))
	go read(after)
	started(2)
	close(hold)
	if a, b := <-before, <-after; a != "1" || b != "2" {
		t.Fatalf("reads around a write got %q and %q", a, b)
	}
	again := make(chan string, 1)
	if read(again); <-again != "2" || calls.Load() != 2 {
		t.Fatal("the older read replaced the newer answer")
	}
}

// A path with a Lifetime says no-store to every client and lives only here.
func TestAProcessOnlyAnswerEndsWithTheNextWrite(t *testing.T) {
	newBoard := func() *fixture {
		f := newFixture(t, 1<<20)
		f.rule, f.control = Rule{Lifetime: 5 * time.Second}, "private, no-store"
		return f
	}
	f := newBoard()
	first := f.get("/v1/stations/a", nil)
	for _, header := range []map[string]string{nil, {"Cache-Control": "no-store"}, {"If-None-Match": first.Header().Get("ETag")}, {"If-None-Match": "*"}} {
		w := f.get("/v1/stations/a", header)
		if f.calls.Load() != 1 || w.Code != http.StatusOK || w.Body.String() != first.Body.String() || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Age") != "" {
			t.Fatalf("%v: calls=%d status=%d %v", header, f.calls.Load(), w.Code, w.Header())
		}
	}
	for _, header := range []map[string]string{{"Signature": "x"}, {"Authorization": "x"}, {"Cookie": "a=b"}, {"X-Unknown": "x"}} {
		before := f.calls.Load()
		if f.get("/v1/stations/a", header); f.calls.Load() != before+1 {
			t.Fatalf("%v was answered from memory", header)
		}
		if w := f.get("/v1/stations/a", nil); w.Body.String() != first.Body.String() {
			t.Fatalf("the answer for %v was kept for everybody", header)
		}
	}
	before := f.calls.Load()
	f.now = f.now.Add(5 * time.Second)
	if f.get("/v1/stations/a", nil); f.calls.Load() != before+1 {
		t.Fatal("the answer outlived its lifetime")
	}
	f.router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/changes", nil))
	if f.get("/v1/stations/a", nil); f.calls.Load() != before+2 {
		t.Fatal("a reader got an answer from before the write")
	}
	for name, change := range map[string]func(*fixture){
		"error":   func(f *fixture) { f.status = http.StatusNotFound },
		"cookie":  func(f *fixture) { f.header = map[string]string{"Set-Cookie": "a=b"} },
		"varying": func(f *fixture) { f.header = map[string]string{"Vary": "Origin"} },
	} {
		f := newBoard()
		change(f)
		f.get("/v1/stations/a", nil)
		if f.get("/v1/stations/a", nil); f.calls.Load() != 2 {
			t.Fatalf("%s: kept", name)
		}
	}
}

func TestUnshareableResponsesAreNeverKept(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"no-store":   func(f *fixture) { f.control = "no-store" },
		"private":    func(f *fixture) { f.control = "private, max-age=60" },
		"revalidate": func(f *fixture) { f.control = "public, max-age=0, must-revalidate" },
		"error":      func(f *fixture) { f.status = http.StatusNotFound },
		"cookie":     func(f *fixture) { f.header = map[string]string{"Set-Cookie": "a=b"} },
		"varying":    func(f *fixture) { f.header = map[string]string{"Vary": "Origin"} },
		"oversized":  func(f *fixture) { f.body = func(int64) string { return strings.Repeat("x", maxEntryBytes+1) } },
	} {
		f := newFixture(t, 1<<20)
		change(f)
		first, second := f.get("/v1/stations/a", nil), f.get("/v1/stations/a", nil)
		if f.calls.Load() != 2 || second.Code != f.status || first.Body.Len() == 0 || second.Header().Get("Cache-Control") != f.control {
			t.Fatalf("%s: calls=%d status=%d", name, f.calls.Load(), second.Code)
		}
	}
	f := newFixture(t, 1<<20)
	f.get("/v1/private", nil)
	if f.get("/v1/private", nil); f.calls.Load() != 2 {
		t.Fatal("a path outside the allowlist was shared")
	}
}

func TestByteBudgetEvictsTheLeastRecentlyUsed(t *testing.T) {
	f := newFixture(t, 3*(entryOverhead+64))
	for _, id := range []string{"a", "b", "c", "a", "d"} {
		f.get("/v1/stations/"+id, nil)
	}
	before := f.calls.Load()
	if f.get("/v1/stations/a", nil); f.calls.Load() != before {
		t.Fatal("the recently used entry was evicted")
	}
	if f.get("/v1/stations/b", nil); f.calls.Load() != before+1 {
		t.Fatal("the oldest entry stayed beyond the budget")
	}
	if f.cache.bytes > f.cache.maxBytes {
		t.Fatalf("bytes=%d", f.cache.bytes)
	}
	off := newFixture(t, 0)
	off.get("/v1/stations/a", nil)
	if off.get("/v1/stations/a", nil); off.calls.Load() != 2 {
		t.Fatal("a zero budget still cached")
	}
}

func TestConcurrentMissesRunOnce(t *testing.T) {
	f := newFixture(t, 1<<20)
	f.hold = make(chan struct{})
	var wg sync.WaitGroup
	bodies := make([]string, 16)
	router := chi.NewRouter()
	router.Use(f.cache.Middleware)
	router.Get("/v1/stations/{id}", func(w http.ResponseWriter, r *http.Request) {
		call := f.calls.Add(1)
		<-f.hold
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(fmt.Sprintf(`{"call":%d}`, call)))
	})
	for i := range bodies {
		wg.Go(func() {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/stations/a", nil))
			bodies[i] = w.Body.String()
		})
	}
	time.Sleep(20 * time.Millisecond)
	close(f.hold)
	wg.Wait()
	for _, body := range bodies {
		if body != `{"call":1}` {
			t.Fatalf("calls=%d body=%q", f.calls.Load(), body)
		}
	}
}

func TestAFailedLeaderDoesNotStrandFollowers(t *testing.T) {
	c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: true} }, nil)
	var calls atomic.Int64
	entered, crash := make(chan struct{}), make(chan struct{})
	handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-crash
			panic("boom")
		}
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(`{}`))
	}))
	go func() {
		defer func() { _ = recover() }()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/a", nil))
	}()
	<-entered
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/a", nil))
		done <- w.Code
	}()
	close(crash)
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Fatalf("follower status %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("follower never finished")
	}
}

// TestALeavingLeaderKeepsTheSharedFill cancels the reader who runs the shared
// miss while many others wait for it.
func TestALeavingLeaderKeepsTheSharedFill(t *testing.T) {
	c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: true} }, nil)
	var calls atomic.Int64
	entered, answer := make(chan struct{}, 64), make(chan struct{})
	handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		entered <- struct{}{}
		select { // a query that ends with its request, like pgx
		case <-r.Context().Done():
			httpapi.WriteError(w, r, http.StatusInternalServerError, "internal", "cancelled", nil)
		case <-answer:
			httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(`{"ok":true}`))
		}
	}))
	ctx, leave := context.WithCancel(context.Background())
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/a", nil))
	<-entered
	const followers = 50
	codes := make(chan int, followers)
	for range followers {
		go func() {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/a", nil))
			codes <- w.Code
		}()
	}
	time.Sleep(20 * time.Millisecond)
	leave()
	time.Sleep(20 * time.Millisecond)
	close(answer)
	for range followers {
		if code := <-codes; code != http.StatusOK {
			t.Fatalf("a follower got %d", code)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("one answer cost %d origin calls", calls.Load())
	}
}

func TestAFillNobodyWaitsForEndsWithItsReader(t *testing.T) {
	c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: true} }, nil)
	entered, ended := make(chan struct{}, 2), make(chan struct{}, 2)
	var calls atomic.Int64
	handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(`{}`))
			return
		}
		entered <- struct{}{}
		<-r.Context().Done()
		ended <- struct{}{}
		time.Sleep(50 * time.Millisecond) // still unwinding when the next reader comes
	}))
	ctx, leave := context.WithCancel(context.Background())
	first := httptest.NewRecorder()
	finished := make(chan struct{})
	go func() {
		handler.ServeHTTP(first, httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/a", nil))
		close(finished)
	}()
	<-entered
	leave()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("the query of a reader who left ran on for nobody")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/a", nil))
	if <-finished; w.Code != http.StatusOK || w.Body.String() != `{}` || calls.Load() != 2 {
		t.Fatalf("next reader: %d %q after %d calls", w.Code, w.Body, calls.Load())
	}
}

func TestFollowersShareAFailureInsteadOfRepeatingIt(t *testing.T) {
	c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: true} }, nil)
	var calls atomic.Int64
	entered, fail := make(chan struct{}, 64), make(chan struct{})
	handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		entered <- struct{}{}
		<-fail
		w.Header().Set("Retry-After", "2")
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "request.overloaded", "busy", nil)
	}))
	answers := make(chan *httptest.ResponseRecorder, 20)
	read := func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/a", nil))
		answers <- w
	}
	go read()
	<-entered
	for range 19 {
		go read()
	}
	time.Sleep(20 * time.Millisecond)
	close(fail)
	for range 20 {
		w := <-answers
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "2" || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "request.overloaded") {
			t.Fatalf("%d %v %q", w.Code, w.Header(), w.Body)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("a failing read ran %d times", calls.Load())
	}
	if read(); (<-answers).Code != http.StatusServiceUnavailable || calls.Load() != 2 {
		t.Fatal("a failure was kept after its readers")
	}
}

func TestASilentTimeoutIsNotAnEmptySuccess(t *testing.T) {
	c := New(1<<20, time.Minute, func(string) Rule { return Rule{Shared: true} }, nil)
	handler := c.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	written := false
	handler.ServeHTTP(statusSpy{httptest.NewRecorder(), &written}, httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/a", nil))
	if written {
		t.Fatal("a read that ran out of time was answered as a success")
	}
}

type statusSpy struct {
	http.ResponseWriter
	written *bool
}

func (s statusSpy) WriteHeader(code int)        { *s.written = true; s.ResponseWriter.WriteHeader(code) }
func (s statusSpy) Write(b []byte) (int, error) { *s.written = true; return s.ResponseWriter.Write(b) }

func TestEachReadReportsItsOutcomeOnce(t *testing.T) {
	seen := map[string]int{}
	var mu sync.Mutex
	c := New(1<<20, time.Minute, func(path string) Rule { return Rule{Shared: path != "/v1/other"} }, nil)
	c.Observe = func(outcome string) {
		mu.Lock()
		seen[outcome]++
		mu.Unlock()
	}
	entered, answer := make(chan struct{}, 1), make(chan struct{})
	handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/a" && r.Header.Get("Cache-Control") == "" {
			entered <- struct{}{}
			<-answer
		}
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=60", []byte(`{}`))
	}))
	read := func(path, control string) {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if control != "" {
			r.Header.Set("Cache-Control", control)
		}
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}
	var readers sync.WaitGroup
	readers.Go(func() { read("/v1/a", "") })
	<-entered
	for range 3 {
		readers.Go(func() { read("/v1/a", "") })
	}
	time.Sleep(20 * time.Millisecond)
	close(answer)
	readers.Wait()
	read("/v1/a", "")
	read("/v1/a", "no-cache")
	read("/v1/other", "")
	if len(seen) != 3 || seen["miss"] != 2 || seen["joined"] != 3 || seen["hit"] != 1 {
		t.Fatalf("outcomes: %v", seen)
	}
}

// slowPhone stops receiving in the middle of its answer.
type slowPhone struct {
	*httptest.ResponseRecorder
	started, resume chan struct{}
	once            *sync.Once
}

func (p slowPhone) Write(b []byte) (int, error) {
	p.once.Do(func() { close(p.started); <-p.resume })
	return p.ResponseRecorder.Write(b)
}

// The answer is ready before the reader who fetched it has received it, so
// nobody else waits for that reader's network, also when the kept answer has
// expired in the meantime or when it is too large to be kept.
func TestNobodyWaitsForTheNetworkOfTheLeadingReader(t *testing.T) {
	for name, size := range map[string]int{"kept": 2, "streamed": maxEntryBytes + 1} {
		t.Run(name, func(t *testing.T) {
			var seconds, calls atomic.Int64
			now := func() time.Time { return time.Unix(1_800_000_000+seconds.Load(), 0) }
			c := New(1<<20, time.Minute, func(string) Rule { return Rule{Lifetime: 5 * time.Second} }, now)
			fetched := make(chan struct{})
			handler := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					<-fetched
				}
				httpapi.WriteJSON(w, r, http.StatusOK, "no-store", make([]byte, size))
			}))
			read := func() (int, error) {
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/a", nil))
				return w.Body.Len(), ctx.Err()
			}
			phone := slowPhone{httptest.NewRecorder(), make(chan struct{}), make(chan struct{}), &sync.Once{}}
			var leading sync.WaitGroup
			leading.Go(func() { handler.ServeHTTP(phone, httptest.NewRequest(http.MethodGet, "/v1/a", nil)) })
			defer func() { close(phone.resume); leading.Wait() }()
			for calls.Load() == 0 {
				time.Sleep(time.Millisecond)
			}
			waiting := make(chan error, 1)
			go func() { _, err := read(); waiting <- err }()
			time.Sleep(20 * time.Millisecond)
			close(fetched)
			<-phone.started
			if err := <-waiting; err != nil {
				t.Fatal("a waiting reader got no answer")
			}
			seconds.Add(6)
			before := calls.Load()
			if got, err := read(); err != nil || got != size || calls.Load() != before+1 {
				t.Fatalf("after the lifetime: %d bytes, %d new calls, %v", got, calls.Load()-before, err)
			}
		})
	}
}
