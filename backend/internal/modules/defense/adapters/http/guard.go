// Package http puts the defence in the path of a request and serves its area
// of the backoffice.
package http

import (
	"context"
	"errors"
	"hash/maphash"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// Kind says what a route is for the defence (B-BR-DEF-05).
type Kind uint8

// Kinds. Only Read and Proof, with Record, Code and CodeSignUp, can be slowed
// down.
const (
	Ignored    Kind = iota // health
	Watched                // needs a session or a signature: only server errors count
	Read                   // anonymous public read
	Record                 // the same of one public record or of a further page
	Proof                  // attempt to prove an identity
	Code                   // the same, and it sends an e-mail
	SignUp                 // makes an account
	CodeSignUp             // the same with a code of the e-mail, which can be guessed
	Write                  // signed change
	Webhook                // call of a payment provider or store
	Entry                  // entry to the backoffice
)

func (k Kind) group() domain.Group {
	switch k {
	case Read, Record:
		return domain.Reads
	case Proof, Code, CodeSignUp:
		return domain.Proofs
	}
	return domain.NoGroup
}

// Path is the path that the router compares.
func Path(u *url.URL) string {
	if u.RawPath != "" {
		return u.RawPath
	}
	return u.Path
}

// signals reads one finished request. An honest client also gets 409, 410 and
// the 401 of an old session, so these say nothing.
func (k Kind) signals(status int, matched bool) domain.Signal {
	var out domain.Signal
	has := func(list ...int) bool {
		for _, s := range list {
			if s == status {
				return true
			}
		}
		return false
	}
	good := status >= 200 && status < 300
	switch k {
	case Ignored:
		return 0
	case Read, Record:
		out = domain.Read
		if k == Record && status == http.StatusOK {
			out |= domain.RecordRead
		}
		if status == statusFull {
			out |= domain.RoomFull
		}
	case Proof, Code:
		if has(http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests) {
			out = domain.ProofRefused
		}
		if k == Code && good {
			out = domain.AccountMade
		}
	case SignUp, CodeSignUp:
		// The proof of a new key guesses nothing: a phone with a slow clock or
		// connection sends an old one.
		if good {
			out = domain.AccountMade
		} else if k == CodeSignUp && has(http.StatusUnauthorized, http.StatusForbidden) {
			out = domain.ProofRefused
		}
	case Write:
		if has(http.StatusBadRequest, http.StatusForbidden, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType,
			http.StatusUnprocessableEntity, http.StatusTooManyRequests) {
			out = domain.WriteRefused
		}
	case Webhook:
		if status >= 400 && status < 500 {
			out = domain.WebhookRefused
		}
	case Entry:
		if has(http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests) {
			out = domain.AdminRefused
		}
	}
	if !matched && has(http.StatusNotFound, http.StatusMethodNotAllowed) {
		return domain.UnknownRoute // no route: not a read, a proof or a write
	}
	// 503 is lack of room or a part that is switched off, not a fault.
	if status >= 500 && status != http.StatusServiceUnavailable && status != statusFull {
		out |= domain.ServerFailed
	}
	return out
}

// Guard counts every request and slows down the clients that the engine holds.
type Guard struct {
	Engine     *domain.Engine
	Classify   func(method, path string) Kind
	Client     func(*http.Request) (string, error)
	Region     func(address string) string
	Exemptions domain.Exemptions
	Now        func() time.Time
	// Failed takes a failure of the defence itself. The request goes on.
	Failed func()

	seed maphash.Seed
}

// NewGuard checks nothing: every field is required.
func NewGuard(g Guard) *Guard {
	g.seed = maphash.MakeSeed()
	return &g
}

// visit is what is known before the handler runs.
type visit struct {
	kind   Kind
	client netip.Prefix
	region string
}

// Middleware goes after the shared cache: an answer from it costs nothing and
// is not counted.
func (g *Guard) Middleware(next http.Handler) http.Handler {
	if g == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.Engine.Mode() == domain.Off {
			next.ServeHTTP(w, r)
			return
		}
		v, wait := g.arrive(r)
		if v.kind == Ignored {
			next.ServeHTTP(w, r)
			return
		}
		if wait > 0 {
			w.Header().Set("Retry-After", readlimit.RetryAfter(wait))
			httpapi.WriteError(w, r, http.StatusTooManyRequests, "request.rate-limited", "too many requests, try again shortly", nil)
			g.leave(r, v, http.StatusTooManyRequests, true) // the attack goes on: it still counts
			return
		}
		rec := &recorder{ResponseWriter: w}
		finished, asked := false, false
		if v.kind == Entry {
			r = r.WithContext(context.WithValue(r.Context(), codeAsked{}, &asked))
		}
		defer func() {
			status := rec.status
			switch {
			case asked:
				status = http.StatusOK // the first of two steps
			case status == 0:
				status = silent(r, finished)
			case status == http.StatusServiceUnavailable && w.Header().Get("Retry-After") != "":
				status = statusFull
			}
			matched := false
			if route := chi.RouteContext(r.Context()); route != nil {
				matched = route.RoutePattern() != ""
			}
			g.leave(r, v, status, matched)
		}()
		next.ServeHTTP(rec, r)
		finished = true
	})
}

// Two results that no answer carries: a client that went away before the answer,
// which no signal reads, and a refusal for lack of room. A 503 without the time
// to come back is a part that is switched off or broken.
const (
	statusLeft = 499
	statusFull = 599
)

// silent is the status of a handler that wrote nothing. The outer middleware
// answers a panic and an expired deadline.
func silent(r *http.Request, finished bool) int {
	deadline, bounded := r.Context().Deadline()
	switch {
	case !finished:
		return http.StatusInternalServerError
	case errors.Is(r.Context().Err(), context.Canceled):
		return statusLeft
	case bounded && !time.Now().Before(deadline):
		return statusFull
	}
	return http.StatusOK
}

// AccountMade counts an account that an entry made: the answer of that entry
// says nothing about it.
func (g *Guard) AccountMade(r *http.Request) {
	if g == nil || g.Engine.Mode() == domain.Off {
		return
	}
	if kind := g.Classify(r.Method, Path(r.URL)); kind == SignUp || kind == CodeSignUp {
		return // counted by its answer
	}
	defer func() {
		if recover() != nil {
			g.Failed()
		}
	}()
	g.Engine.Record(g.Now(), domain.Event{Region: "unknown", Signals: domain.AccountMade, Counted: true})
}

type codeAsked struct{}

// CodeAsked says that an entry had the right key and asks for the code of the
// second factor. The answer is 403, but nothing was refused: the panel repeats
// the login with the code (B-BR-BO-65).
func CodeAsked(r *http.Request) {
	if asked, ok := r.Context().Value(codeAsked{}).(*bool); ok {
		*asked = true
	}
}

// further is the cursor of a further page of a list. The name can be encoded
// like the value.
func further(u *url.URL) (string, bool) {
	if !strings.Contains(u.RawQuery, "cursor") && !strings.Contains(u.RawQuery, "%") {
		return "", false
	}
	query := u.Query()
	return query.Get("cursor"), query.Has("cursor")
}

// program is what the client says that it is, as a number that means nothing
// outside this process.
func (g *Guard) program(r *http.Request) uint64 {
	var h maphash.Hash
	h.SetSeed(g.seed)
	for _, name := range [...]string{"User-Agent", "Accept-Language"} {
		value := r.Header.Get(name)
		_, _ = h.WriteString(value[:min(len(value), 256)])
		_ = h.WriteByte(0)
	}
	return h.Sum64()
}

// arrive classifies the request and asks for its place. A failure lets the
// request pass (B-BR-DEF-10).
func (g *Guard) arrive(r *http.Request) (v visit, wait time.Duration) {
	defer func() {
		if recover() != nil {
			v, wait = visit{}, 0
			g.Failed()
		}
	}()
	v.kind = g.Classify(r.Method, Path(r.URL))
	if v.kind == Read {
		if _, ok := further(r.URL); ok {
			v.kind = Record // a further page of a list has other records
		}
	}
	if v.kind == Ignored {
		return v, 0
	}
	v.region = "unknown"
	if address, err := g.Client(r); err == nil {
		v.client, v.region = g.Exemptions.Client(address), g.Region(address)
	}
	if group := v.kind.group(); group != domain.NoGroup && g.Engine.Mode() >= domain.Suggest {
		if w, ok := g.Engine.Allow(g.Now(), v.client, group, g.program(r)); !ok {
			wait = max(w, time.Millisecond)
		}
	}
	return v, wait
}

func (g *Guard) leave(r *http.Request, v visit, status int, matched bool) {
	defer func() {
		if recover() != nil {
			g.Failed()
		}
	}()
	ev := domain.Event{Client: v.client, Region: v.region, Signals: v.kind.signals(status, matched)}
	if ev.Signals&domain.RecordRead != 0 {
		ev.Record = maphash.String(g.seed, record(r.URL))
	}
	g.Engine.Record(g.Now(), ev)
}

// record names what was read. Every screen of one station is one record.
func record(u *url.URL) string {
	path := strings.TrimPrefix(Path(u), "/v1/")
	if rest, ok := strings.CutPrefix(path, "stations/"); ok && !strings.HasPrefix(rest, "by-cnpj/") {
		path, _, _ = strings.Cut(rest, "/")
	}
	if page, ok := further(u); ok {
		path += "?" + page
	}
	return path
}

// recorder sees the status and hides nothing of the writer below.
type recorder struct {
	http.ResponseWriter
	status int
}

func (w *recorder) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *recorder) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(body)
}

func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *recorder) FlushError() error {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
