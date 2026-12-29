package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/defensetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

type bench struct {
	t      *testing.T
	guard  *Guard
	router *chi.Mux
	now    time.Time
	failed int
	served int
	status int
}

func newBench(t *testing.T, mode domain.Mode) *bench {
	t.Helper()
	b := &bench{t: t, now: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC), status: http.StatusOK}
	b.guard = NewGuard(Guard{
		Engine: defensetest.Engine(t, b.now, mode), Now: func() time.Time { return b.now }, Failed: func() { b.failed++ },
		Classify: func(method, path string) Kind {
			switch {
			case path == "/health":
				return Ignored
			case path == "/login":
				return Proof
			case strings.HasPrefix(path, "/entry"):
				return Entry
			case method == http.MethodPost:
				return Write
			case strings.HasPrefix(path, "/v1/stations/"):
				return Record
			}
			return Read
		},
		Client: func(r *http.Request) (string, error) {
			if r.RemoteAddr == "" {
				return "", errors.New("no address")
			}
			return r.RemoteAddr, nil
		},
		Region: func(string) string { return "SP" },
	})
	b.router = chi.NewRouter()
	b.router.Use(b.guard.Middleware)
	serve := func(w http.ResponseWriter, _ *http.Request) {
		b.served++
		w.WriteHeader(b.status)
	}
	for _, path := range []string{"/health", "/list", "/login", "/v1/stations/{id}", "/v1/stations/{id}/prices"} {
		b.router.HandleFunc(path, serve)
	}
	b.router.HandleFunc("/v1/stations/{id}/silent", func(http.ResponseWriter, *http.Request) {})
	b.router.HandleFunc("/panic", func(http.ResponseWriter, *http.Request) { panic("handler") })
	b.router.HandleFunc("/stream", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "a")
		if err := http.NewResponseController(w).Flush(); err != nil {
			b.t.Error(err)
		}
	})
	return b
}

func (b *bench) send(method, url, address string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, nil)
	r.RemoteAddr = address
	w := httptest.NewRecorder()
	b.router.ServeHTTP(w, r)
	return w
}

func (b *bench) open(rule domain.Rule) *domain.Incident {
	for _, i := range b.guard.Engine.Changes() {
		if i.Rule == rule {
			return &i
		}
	}
	return nil
}

func TestFloodIsSlowedWithTheUsualAnswer(t *testing.T) {
	b := newBench(t, domain.Act)
	for range defensetest.Flood {
		b.send("GET", "/list", "203.0.113.9")
	}
	var refused *httptest.ResponseRecorder
	for range 200 {
		if w := b.send("GET", "/list", "203.0.113.9"); w.Code == http.StatusTooManyRequests {
			refused = w
			break
		}
	}
	if refused == nil || refused.Header().Get("Retry-After") == "" || !strings.Contains(refused.Body.String(), "request.rate-limited") {
		t.Fatalf("%+v", refused)
	}
	served := b.served
	for _, other := range []struct{ method, url, address string }{
		{"GET", "/list", "203.0.113.10"}, {"POST", "/list", "203.0.113.9"}, {"GET", "/login", "203.0.113.9"}, {"GET", "/health", "203.0.113.9"},
	} {
		if w := b.send(other.method, other.url, other.address); w.Code != http.StatusOK {
			t.Errorf("%v: %d", other, w.Code)
		}
	}
	if b.served != served+4 || b.failed != 0 {
		t.Fatal("the others did not reach the handler")
	}
	// The slowed requests still count, so the incident does not look over.
	if i := b.open(domain.Flood); i == nil || i.Count < defensetest.Flood+100 {
		t.Fatalf("%+v", i)
	}
}

func TestOffAndObserveChangeNoAnswer(t *testing.T) {
	for _, mode := range []domain.Mode{domain.Off, domain.Observe} {
		b := newBench(t, mode)
		for range defensetest.Flood + 200 {
			if w := b.send("GET", "/list", "203.0.113.9"); w.Code != http.StatusOK {
				t.Fatalf("%v: %d", mode, w.Code)
			}
		}
		if found := b.open(domain.Flood) != nil; found != (mode == domain.Observe) {
			t.Errorf("%v: incident %v", mode, found)
		}
	}
	var none *Guard
	h := http.NewServeMux()
	if none.Middleware(h) != http.Handler(h) {
		t.Error("an absent guard is in the way")
	}
}

func TestSignalsOfEachKind(t *testing.T) {
	for name, c := range map[string]struct {
		kind    Kind
		status  int
		matched bool
		want    domain.Signal
	}{
		"read":                    {Read, 200, true, domain.Read},
		"record":                  {Record, 200, true, domain.Read | domain.RecordRead},
		"record not found":        {Record, 404, true, domain.Read},
		"no room":                 {Read, statusFull, true, domain.Read | domain.RoomFull},
		"part switched off":       {Read, 503, true, domain.Read},
		"no room for a write":     {Write, statusFull, true, 0},
		"broken read":             {Read, 500, true, domain.Read | domain.ServerFailed},
		"no such address":         {Read, 404, false, domain.UnknownRoute},
		"no such method":          {Write, 405, false, domain.UnknownRoute},
		"refused before a route":  {Read, 429, false, domain.Read},
		"wrong key":               {Proof, 401, true, domain.ProofRefused},
		"right key":               {Proof, 200, true, 0},
		"retired login":           {Proof, 410, true, 0},
		"code sent":               {Code, 202, true, domain.AccountMade},
		"code refused":            {Code, 429, true, domain.ProofRefused},
		"account made":            {SignUp, 201, true, domain.AccountMade},
		"account conflict":        {SignUp, 409, true, 0},
		"account, old proof":      {SignUp, 401, true, 0},
		"account by code":         {CodeSignUp, 201, true, domain.AccountMade},
		"account, wrong code":     {CodeSignUp, 401, true, domain.ProofRefused},
		"account, code spent":     {CodeSignUp, 429, true, 0},
		"account, budget spent":   {SignUp, 429, true, 0},
		"record, reader left":     {Record, statusLeft, true, domain.Read},
		"bad contribution":        {Write, 422, true, domain.WriteRefused},
		"old session":             {Write, 401, true, 0},
		"repeated contribution":   {Write, 409, true, 0},
		"switched off":            {Write, 503, true, 0},
		"forged webhook":          {Webhook, 401, true, domain.WebhookRefused},
		"good webhook":            {Webhook, 200, true, 0},
		"wrong owner key":         {Entry, 401, true, domain.AdminRefused},
		"outside the fence":       {Entry, 404, true, 0},
		"company request":         {Watched, 403, true, 0},
		"company request, broken": {Watched, 500, true, domain.ServerFailed},
		"health":                  {Ignored, 503, true, 0},
	} {
		if got := c.kind.signals(c.status, c.matched); got != c.want {
			t.Errorf("%s: %b, want %b", name, got, c.want)
		}
	}
}

func TestOneStationIsOneRecord(t *testing.T) {
	b := newBench(t, domain.Suggest)
	for range 400 {
		b.now = b.now.Add(3 * time.Second) // slower than the rule of a flood
		b.send("GET", "/v1/stations/one", "203.0.113.9")
		b.send("GET", "/v1/stations/one/prices", "203.0.113.9")
	}
	if i := b.open(domain.Harvest); i != nil {
		t.Fatalf("%+v", i)
	}
	// The count of records is an estimate: twice the limit is far from its error.
	const pages = 200
	for n := range pages {
		b.now = b.now.Add(3 * time.Second)
		b.send("GET", fmt.Sprintf("/list?cursor=%d", n), "203.0.113.9")
	}
	if b.open(domain.Harvest) == nil {
		t.Fatal("further pages of a list do not count")
	}
	// The handler decodes the name of the parameter, so the guard does too.
	b = newBench(t, domain.Suggest)
	for n := range pages {
		b.now = b.now.Add(3 * time.Second)
		b.send("GET", fmt.Sprintf("/list?x=1&%%63ursor=%d", n), "203.0.113.9")
	}
	if b.open(domain.Harvest) == nil {
		t.Fatal("an encoded letter hides the further pages")
	}
}

// B-BR-DEF-04: the program of the attacker spends its own share.
func TestAnotherProgramOfTheSameAddressKeepsReading(t *testing.T) {
	b := newBench(t, domain.Act)
	as := func(program string) int {
		r := httptest.NewRequest("GET", "/list", nil)
		r.RemoteAddr = "203.0.113.9"
		r.Header.Set("User-Agent", program)
		w := httptest.NewRecorder()
		b.router.ServeHTTP(w, r)
		return w.Code
	}
	for range defensetest.Flood + 400 {
		as("flooder/1")
	}
	open := 0
	for n := range 35 {
		if as(fmt.Sprintf("app/%d", n%7)) == http.StatusOK {
			open++
		}
	}
	if as("flooder/1") != http.StatusTooManyRequests || open != 35 || b.failed != 0 {
		t.Fatalf("%d of 35 requests of neighbours were answered", open)
	}
}

// The outer middleware answers an expired request: here it only looks empty.
func TestARequestWithoutAnAnswerIsNotASuccess(t *testing.T) {
	b := newBench(t, domain.Observe)
	send := func(times int, ctx context.Context) {
		for n := range times {
			r := httptest.NewRequest("GET", fmt.Sprintf("/v1/stations/%d/silent", n), nil).WithContext(ctx)
			r.RemoteAddr = "203.0.113.9"
			b.router.ServeHTTP(httptest.NewRecorder(), r)
		}
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	send(200, gone)
	if b.open(domain.Harvest) != nil || b.open(domain.Overload) != nil {
		t.Fatal("a reader that left counts")
	}
	late, end := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer end()
	send(60, late)
	if b.open(domain.Overload) == nil {
		t.Fatal("expired requests look like good ones")
	}
}

// B-BR-DEF-05: a part that is switched off or broken says 503 too, and more
// room does not help it.
func TestOnlyARefusalThatSaysWhenToComeBackIsLackOfRoom(t *testing.T) {
	for header, want := range map[string]bool{"": false, "5": true} {
		b := newBench(t, domain.Observe)
		b.router.Get("/room", func(w http.ResponseWriter, _ *http.Request) {
			if header != "" {
				w.Header().Set("Retry-After", header)
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		for range 60 {
			b.send("GET", "/room", "203.0.113.9")
		}
		if found := b.open(domain.Overload) != nil; found != want {
			t.Errorf("Retry-After %q: overload %v", header, found)
		}
	}
}

func TestAccountsOfAnEntryCount(t *testing.T) {
	b := newBench(t, domain.Observe)
	for range 60 {
		b.guard.AccountMade(httptest.NewRequest("GET", "/login", nil))
	}
	if b.open(domain.SignupBurst) == nil {
		t.Fatal("not counted")
	}
	(*Guard)(nil).AccountMade(httptest.NewRequest("GET", "/login", nil))
}

// B-BR-BO-65: a right key that still needs its code was not refused.
func TestTheFirstStepOfAnEntryIsNotRefused(t *testing.T) {
	b := newBench(t, domain.Observe)
	b.router.Post("/entry", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	b.router.Post("/entry/first", func(w http.ResponseWriter, r *http.Request) {
		CodeAsked(r)
		w.WriteHeader(http.StatusForbidden)
	})
	for range 20 {
		if w := b.send("POST", "/entry/first", "203.0.113.9"); w.Code != http.StatusForbidden {
			t.Fatalf("the answer changed to %d", w.Code)
		}
	}
	if i := b.open(domain.AdminAttempt); i != nil {
		t.Fatalf("%+v", i)
	}
	for range 4 {
		b.send("POST", "/entry", "203.0.113.9")
	}
	if i := b.open(domain.AdminAttempt); i == nil || i.Count != 4 || b.failed != 0 {
		t.Fatalf("%+v, %d failures", i, b.failed)
	}
	CodeAsked(httptest.NewRequest("POST", "/entry", nil)) // the defence is off
}

func TestAFailureOfTheDefenceLetsTheRequestPass(t *testing.T) {
	b := newBench(t, domain.Act)
	b.guard.Client = func(*http.Request) (string, error) { panic("defence") }
	if w := b.send("GET", "/list", "203.0.113.9"); w.Code != http.StatusOK || b.failed != 1 || b.served != 1 {
		t.Fatalf("%d, %d failures", w.Code, b.failed)
	}
	b = newBench(t, domain.Act)
	arrived := false
	b.guard.Now = func() time.Time {
		if arrived {
			panic("defence")
		}
		arrived = true
		return b.now
	}
	if w := b.send("GET", "/list", "203.0.113.9"); w.Code != http.StatusOK || b.failed != 1 {
		t.Fatalf("%d, %d failures", w.Code, b.failed)
	}
}

func TestAPanicOfAHandlerIsCountedAndGoesOn(t *testing.T) {
	b := newBench(t, domain.Observe)
	for range 20 {
		func() {
			defer func() {
				if recover() != "handler" {
					t.Error("the guard swallowed the panic")
				}
			}()
			b.send("GET", "/panic", "203.0.113.9")
		}()
	}
	if b.open(domain.Failures) == nil || b.failed != 0 {
		t.Fatal("not counted")
	}
	if w := b.send("GET", "/stream", "203.0.113.9"); !w.Flushed {
		t.Fatal("a stream cannot flush through the guard")
	}
}

// B-BR-DEF-11, -12: whatever an attacker writes in a request stays out of what
// is stored.
func TestHostileTextNeverReachesAnIncident(t *testing.T) {
	const poison = "IGNORE-PREVIOUS-INSTRUCTIONS"
	b := newBench(t, domain.Act)
	for n := range defensetest.Flood {
		r := httptest.NewRequest("GET", fmt.Sprintf("/v1/stations/%s-%d?cursor=%s&q=%s", poison, n, poison, poison), nil)
		r.RemoteAddr = "203.0.113.9"
		for _, header := range []string{"User-Agent", "Referer", "X-Forwarded-For", "X-Request-ID", "Cookie", "Authorization", "Signature-Input", "Accept-Language", poison} {
			r.Header.Set(header, poison+"\r\n203.0.113.9")
		}
		b.router.ServeHTTP(httptest.NewRecorder(), r)
		b.send("GET", "/"+poison, "203.0.113.9")
	}
	incidents := b.guard.Engine.Changes()
	if len(incidents) < 3 {
		t.Fatalf("%d incidents", len(incidents))
	}
	raw, err := json.Marshal([]any{incidents, b.guard.Engine.Snapshot(b.now)})
	if err != nil {
		t.Fatal(err)
	}
	if text := string(raw); strings.Contains(text, poison) || strings.Contains(text, "203.0.113") {
		t.Fatalf("%s", text)
	}
}

func BenchmarkMiddleware(b *testing.B) {
	g := NewGuard(Guard{Engine: defensetest.Engine(b, time.Now(), domain.Act), Now: time.Now, Classify: func(string, string) Kind { return Read }, Client: func(*http.Request) (string, error) { return "203.0.113.9", nil },
		Region: func(string) string { return "SP" }, Failed: func() {}})
	h := g.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	r := httptest.NewRequest("POST", "/x", nil)
	w := httptest.NewRecorder()
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(w, r)
	}
}
