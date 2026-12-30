package modulehealth

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	queries "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/modulehealth"
)

const (
	bucket = 5 * time.Minute
	// slowAnswer is the budget of an answer that a person waits for.
	slowAnswer = time.Second
	// keepCounts is how long counts wait for a database that is away. Older ones
	// would be told in the wrong five minutes.
	keepCounts = 10 * time.Minute
)

type sample struct{ answered, failed, refused, slow int64 }

// Sampler counts the answers of the API by module (B-BR-MODULE-03). It keeps
// counts only: no address, no account, no path with a value in it.
type Sampler struct {
	// Patient tells the requests that last by design, such as a live stream.
	Patient func(*http.Request) bool

	contracts []Contract
	owners    sync.Map // route template -> module
	mu        sync.Mutex
	counts    map[string]*sample
	since     time.Time
	now       func() time.Time
}

// NewSampler counts for these contracts.
func NewSampler(contracts []Contract) *Sampler {
	return &Sampler{contracts: contracts, counts: map[string]*sample{}, now: time.Now}
}

// Middleware goes outside of the shared cache, so that an answer from it counts
// as the good answer that the person got.
func (s *Sampler) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := s.now()
		finished := false
		defer func() {
			status := rec.Status()
			switch {
			case !finished:
				status = http.StatusInternalServerError
			case status == 0:
				status = http.StatusOK
			}
			s.count(r, status, rec.Header().Get("Retry-After") != "", s.now().Sub(start))
		}()
		next.ServeHTTP(rec, r)
		finished = true
	})
}

func (s *Sampler) count(r *http.Request, status int, retry bool, took time.Duration) {
	routes := chi.RouteContext(r.Context())
	if routes == nil {
		return
	}
	route := routes.RoutePattern()
	// An address that does not exist says nothing about a module, and an answer
	// that nobody waited for is cut in the middle.
	if route == "" || route == "/*" || errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	module, known := s.owners.Load(route)
	if !known {
		module, _ = s.owners.LoadOrStore(route, Owner(s.contracts, route))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	one := s.counts[module.(string)]
	if one == nil {
		one = &sample{}
		s.counts[module.(string)] = one
	}
	if s.since.IsZero() {
		s.since = s.now()
	}
	// A refusal that says when to come back protects the service on purpose.
	if retry && (status == http.StatusServiceUnavailable || status == http.StatusTooManyRequests) {
		one.refused++
		return
	}
	one.answered++
	if status >= http.StatusInternalServerError {
		one.failed++
	}
	if took >= slowAnswer && (s.Patient == nil || !s.Patient(r)) {
		one.slow++
	}
}

// Flush stores the counts and starts again. What could not be stored waits for
// the next time, for a while.
func (s *Sampler) Flush(ctx context.Context, pool *pgxpool.Pool) error {
	s.mu.Lock()
	counts, since := s.counts, s.since
	s.counts, s.since = map[string]*sample{}, time.Time{}
	s.mu.Unlock()
	if len(counts) == 0 {
		return nil
	}
	now := s.now()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := queries.New(tx)
		for module, c := range counts {
			if err := q.AddSample(ctx, queries.AddSampleParams{
				Bucket: at(now.Truncate(bucket)), Module: module,
				Answered: c.answered, Failed: c.failed, Refused: c.refused, Slow: c.slow,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && now.Sub(since) < keepCounts {
		s.giveBack(counts, since)
	}
	return err
}

func (s *Sampler) giveBack(counts map[string]*sample, since time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for module, c := range counts {
		one := s.counts[module]
		if one == nil {
			s.counts[module] = c
			continue
		}
		one.answered += c.answered
		one.failed += c.failed
		one.refused += c.refused
		one.slow += c.slow
	}
	s.since = since
}

// Run stores the counts every interval and once more at the end. A fault is told
// once, until it works again: the request path never depends on it.
func (s *Sampler) Run(ctx context.Context, pool *pgxpool.Pool, interval time.Duration, failed func(context.Context, error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	quiet := false
	flush := func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err := s.Flush(ctx, pool)
		if err != nil && !quiet {
			failed(ctx, err)
		}
		quiet = err != nil
	}
	for {
		select {
		case <-ctx.Done():
			flush(context.WithoutCancel(ctx))
			return
		case <-ticker.C:
			flush(ctx)
		}
	}
}

func at(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t.UTC(), Valid: true} }
