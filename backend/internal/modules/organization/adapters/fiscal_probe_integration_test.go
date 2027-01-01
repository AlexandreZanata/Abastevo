//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The probe never samples SQL, parameters, private payloads or identities.
type sustainedTracer struct{}
type queryCounterKey struct{}

func (sustainedTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if count, ok := ctx.Value(queryCounterKey{}).(*atomic.Int64); ok {
		count.Add(1)
	}
	return ctx
}
func (sustainedTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type probeSample struct {
	elapsed time.Duration
	code    int
	queries int64
}

type probeStats struct {
	times               []time.Duration
	failures, errors5xx int
	queries             int64
}

func (p *probeStats) add(s probeSample) {
	p.times = append(p.times, s.elapsed)
	p.queries += s.queries
	if s.code != http.StatusOK {
		p.failures++
	}
	if s.code >= 500 && s.code <= 599 {
		p.errors5xx++
	}
}

func (p probeStats) percentile(n int) time.Duration {
	if len(p.times) == 0 {
		return 0
	}
	ordered := slices.Clone(p.times)
	slices.Sort(ordered)
	return ordered[(len(ordered)*n+99)/100-1]
}

func (p probeStats) report(t *testing.T, window, route string) {
	n := len(p.times)
	t.Logf("probe window=%s route=%s n=%d errors=%d 5xx=%d p50_us=%d p95_us=%d p99_us=%d db_queries=%d queries_per_call=%.2f",
		window, route, n, p.failures, p.errors5xx, p.percentile(50).Microseconds(), p.percentile(95).Microseconds(), p.percentile(99).Microseconds(), p.queries, float64(p.queries)/float64(max(1, n)))
}

type loopbackProbe struct {
	client   *http.Client
	host     string
	queries  [3]string
	counters sync.Map
}

func newProbe(t *testing.T, router http.Handler, queries [3]string) *loopbackProbe {
	t.Helper()
	p := &loopbackProbe{queries: queries}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Load-Sequence")
		r.Header.Del("X-Load-Sequence")
		counter, ok := p.counters.Load(key)
		if !ok {
			w.WriteHeader(400)
			return
		}
		router.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), queryCounterKey{}, counter)))
	}))
	t.Cleanup(upstream.Close)
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal("local origin")
	}
	transport := &http.Transport{MaxIdleConnsPerHost: 64, MaxIdleConns: 64}
	t.Cleanup(transport.CloseIdleConnections)
	proxy := httptest.NewTLSServer(&httputil.ReverseProxy{
		Transport: transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		Rewrite:   func(req *httputil.ProxyRequest) { req.SetURL(target); req.Out.Host = req.In.Host },
	})
	t.Cleanup(proxy.Close)
	client := proxy.Client()
	client.Timeout = 12 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	local := client.Transport.(*http.Transport)
	local.Proxy = nil
	local.MaxIdleConnsPerHost = 64
	t.Cleanup(client.CloseIdleConnections)
	p.client, p.host = client, proxy.Listener.Addr().String()
	return p
}

type probeBody struct {
	Code       string            `json:"code"`
	Items      []json.RawMessage `json:"items"`
	ID         string            `json:"station_id"`
	Payable    string            `json:"payable_centavos"`
	Receivable string            `json:"receivable_centavos"`
	Net        string            `json:"net_centavos"`
	Unmatched  int               `json:"unmatched"`
	More       bool              `json:"more"`
}

func (p *loopbackProbe) call(ctx context.Context, sequence int, route int, r *http.Request) (int, int64) {
	var queries atomic.Int64
	key := strconv.Itoa(sequence)
	p.counters.Store(key, &queries)
	defer p.counters.Delete(key)
	r.Header.Set("X-Load-Sequence", key)
	r.RequestURI = ""
	r.URL.Host = p.host
	response, err := p.client.Do(r.WithContext(ctx))
	if err != nil {
		return 0, queries.Load()
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	var obj probeBody
	code := response.StatusCode
	if response.TLS == nil || err != nil || json.Unmarshal(body, &obj) != nil {
		if code >= 500 {
			return code, queries.Load()
		}
		return -1, queries.Load()
	}
	if code == 429 {
		if route != 3 || obj.Code != "RATE_LIMITED" || response.Header.Get("Retry-After") != "2" || response.Header.Get("X-Fiscal-Used") != "" {
			code = -1
		}
	} else if code == 200 {
		valid := false
		switch route {
		case 0:
			valid = len(obj.Items) == 20
		case 1:
			valid = obj.ID != "" && strings.HasSuffix(p.queries[1], "/"+obj.ID)
		case 2:
			valid = len(obj.Items) == 10
		case 3:
			valid = len(obj.Items) == 50 && obj.More && obj.Payable == "5000000" && obj.Receivable == "0" && obj.Net == "-5000000" && obj.Unmatched == 20000 && response.Header.Get("X-Fiscal-Used") != ""
		}
		if !valid {
			code = -1
		}
	}
	return code, queries.Load()
}

type arrival struct {
	route  int
	due    time.Duration
	sample probeSample
}

const publicRate = 15
const signedRate = 10

// Both streams use the same monotonic origin. A slow request never delays
// the next scheduled start, and exhaustion of the local cap fails the run.
func (p *loopbackProbe) window(t *testing.T, reader fiscalIntegration, month string, pool *pgxpool.Pool, mixed bool) int {
	t.Helper()
	name, seconds := "baseline", 10
	if mixed {
		name, seconds = "mixed", 60
	}
	plan := make([]arrival, 0, seconds*(publicRate+signedRate))
	for i := range seconds * publicRate {
		plan = append(plan, arrival{route: i % 3, due: time.Second * time.Duration(i) / publicRate})
	}
	if mixed {
		for i := range seconds * signedRate {
			plan = append(plan, arrival{route: 3, due: time.Second * time.Duration(i) / signedRate})
		}
		slices.SortStableFunc(plan, func(a, b arrival) int { return int((a.due - b.due).Nanoseconds() / 1000) })
	}
	slots := make(chan struct{}, 64)
	var group sync.WaitGroup
	misses := 0
	before := pool.Stat()
	start := time.Now()
	for i := range plan {
		step := &plan[i]
		due := start.Add(step.due)
		if delay := time.Until(due); delay > 0 {
			time.Sleep(delay)
		}
		select {
		case slots <- struct{}{}:
		default:
			misses++
			continue
		}
		var r *http.Request
		if step.route == 3 {
			r = reader.sign(t, "cash/read", fiscalBody{"month": month}, 0)
		} else {
			r = httptest.NewRequest(http.MethodGet, deviceTestOrigin+p.queries[step.route], nil)
		}
		group.Go(func() {
			defer func() { <-slots }()
			code, count := p.call(t.Context(), i, step.route, r)
			step.sample = probeSample{time.Since(due), code, count}
		})
	}
	group.Wait()
	elapsed := time.Since(start)
	after := pool.Stat()
	t.Logf("probe window=%s seconds=%d elapsed_ms=%d dropped=%d pool_waits=%d pool_wait_us=%d canceled_acquires=%d", name, seconds, elapsed.Milliseconds(), misses, after.EmptyAcquireCount()-before.EmptyAcquireCount(), (after.EmptyAcquireWaitTime() - before.EmptyAcquireWaitTime()).Microseconds(), after.CanceledAcquireCount()-before.CanceledAcquireCount())
	var public, accepted, refused, invalid probeStats
	var routes [3]probeStats
	for _, s := range plan {
		if s.route < 3 {
			routes[s.route].add(s.sample)
			public.add(s.sample)
		} else {
			switch s.sample.code {
			case 200:
				accepted.add(s.sample)
			case 429:
				// Count only verified slot refusals. This bucket treats them as expected.
				event := s.sample
				event.code = 200
				refused.add(event)
			default:
				invalid.add(s.sample)
			}
		}
	}
	for i, label := range []string{"search", "detail", "nearby"} {
		routes[i].report(t, name, label)
	}
	public.report(t, name, "public")
	if len(public.times) != seconds*publicRate || misses != 0 || public.failures > 0 || public.errors5xx*100 >= len(public.times) || public.percentile(95) > 300*time.Millisecond || public.percentile(99) > time.Second {
		t.Error("public budget or offered rate missed", name)
	}
	if mixed {
		accepted.report(t, name, "signed")
		refused.report(t, name, "slot-429")
		invalid.report(t, name, "unexpected")
		if len(accepted.times) == 0 || len(refused.times) == 0 || refused.queries == 0 || invalid.failures != 0 || len(accepted.times)+len(refused.times) != seconds*signedRate {
			t.Error("incomplete saturation or unexpected signed response")
		}
	}
	return len(accepted.times)
}

func runSustained(t *testing.T, router http.Handler, reader fiscalIntegration, month string, queries [3]string, pool *pgxpool.Pool) int {
	t.Helper()
	p := newProbe(t, router, queries)
	p.window(t, reader, month, pool, false)
	return p.window(t, reader, month, pool, true)
}
