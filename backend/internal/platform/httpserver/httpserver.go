// Package httpserver is the bounded HTTP server and its middleware chain.
//
// Transport concerns only: request IDs, body caps, read/write/idle timeouts,
// panic recovery and graceful drain. No business rules live in middleware.
// Access records carry method, route template, status, duration and a stable
// code; raw paths, queries, bodies, IPs and headers are never logged.
package httpserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// Default transport policy. ShutdownTimeout comes from process config.
const (
	DefaultReadTimeout       = 15 * time.Second
	DefaultReadHeaderTimeout = 5 * time.Second
	DefaultWriteTimeout      = 15 * time.Second
	DefaultIdleTimeout       = 60 * time.Second
	// DefaultRequestTimeout ends below DefaultWriteTimeout, so a request that
	// ran out of time still gets its answer instead of a cut connection.
	DefaultRequestTimeout = 12 * time.Second
)

// Router is the chi router composition roots register routes on.
type Router = chi.Router

// Options configures the server. Durations map to http.Server semantics;
// ShutdownTimeout bounds the drain after cancellation.
type Options struct {
	Addr               string
	ReadTimeout        time.Duration
	ReadHeaderTimeout  time.Duration
	WriteTimeout       time.Duration
	IdleTimeout        time.Duration
	ShutdownTimeout    time.Duration
	ShutdownDrainDelay time.Duration
	MaxBodyBytes       int64
	// BodyLimit optionally supplies a route-specific cap. Nonpositive values
	// preserve the default; the composition root owns exceptional routes.
	BodyLimit func(*http.Request) int64
	// RequestTimeout ends a handler's context, so work whose response can no
	// longer be written releases its resources. LongLived exempts streams.
	RequestTimeout time.Duration
	LongLived      func(*http.Request) bool
	// Deadline optionally supplies a route-specific RequestTimeout. A longer
	// one also moves the write deadline. Nonpositive values preserve the default.
	Deadline func(*http.Request) time.Duration
	Logger   *telemetry.Logger
}

// Server is a gracefully draining HTTP server bound at construction.
type Server struct {
	http       *http.Server
	listener   net.Listener
	shutdown   time.Duration
	drainDelay time.Duration
	draining   atomic.Bool
}

// New binds Addr immediately so misconfiguration fails fast, before serving.
func New(opts Options, handler http.Handler) (*Server, error) {
	if _, _, err := net.SplitHostPort(opts.Addr); err != nil {
		return nil, fmt.Errorf("httpserver: addr must be a valid host:port")
	}
	if opts.ReadTimeout < 0 || opts.WriteTimeout < 0 || opts.IdleTimeout < 0 || opts.RequestTimeout < 0 {
		return nil, fmt.Errorf("httpserver: timeouts must not be negative")
	}
	if opts.WriteTimeout > 0 && opts.RequestTimeout >= opts.WriteTimeout {
		return nil, fmt.Errorf("httpserver: request timeout must end before the write timeout")
	}
	if opts.ReadHeaderTimeout <= 0 {
		return nil, fmt.Errorf("httpserver: header timeout must be positive")
	}
	if opts.ShutdownTimeout <= 0 {
		return nil, fmt.Errorf("httpserver: shutdown timeout must be positive")
	}
	if opts.ShutdownDrainDelay < 0 || opts.ShutdownDrainDelay > 30*time.Second {
		return nil, fmt.Errorf("httpserver: shutdown drain delay must be between 0 and 30 seconds")
	}
	if opts.MaxBodyBytes <= 0 {
		return nil, fmt.Errorf("httpserver: body cap must be positive")
	}
	if opts.Logger == nil {
		return nil, fmt.Errorf("httpserver: logger is required")
	}
	if handler == nil {
		return nil, fmt.Errorf("httpserver: handler is required")
	}
	listener, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return nil, fmt.Errorf("httpserver: listen: %w", err)
	}
	// Request IDs are assigned outside chi so unmatched probes carry one too;
	// access logging lives inside the router where the matched template is
	// visible (chi skips Use middlewares on its default 404 path, which is
	// why NewRouter sets explicit handlers below).
	srv := &Server{listener: listener, shutdown: opts.ShutdownTimeout, drainDelay: opts.ShutdownDrainDelay}
	bounded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A leaving process still answers, but tells the proxy to open its
		// next connection elsewhere: a kept one would pin traffic here.
		if srv.draining.Load() {
			w.Header().Set("Connection", "close")
		}
		if srv.draining.Load() && r.URL.Path == "/health/ready" {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("{\"status\":\"not_ready\"}\n"))
			return
		}
		limit := opts.MaxBodyBytes
		if opts.BodyLimit != nil {
			if selected := opts.BodyLimit(r); selected > 0 {
				limit = selected
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if opts.RequestTimeout > 0 && (opts.LongLived == nil || !opts.LongLived(r)) {
			timeout := opts.RequestTimeout
			if opts.Deadline != nil {
				if selected := opts.Deadline(r); selected > 0 {
					timeout = selected
				}
			}
			// The answer may take as long as its request, and the margin between
			// the two defaults stays: late work still gets an answer. net/http
			// sets WriteTimeout again for the next request of the connection.
			if opts.WriteTimeout > 0 && timeout > opts.RequestTimeout {
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout + opts.WriteTimeout - opts.RequestTimeout))
			}
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			r = r.WithContext(ctx)
		}
		handler.ServeHTTP(w, r)
	})
	chained := requestID(bounded)
	srv.http = &http.Server{
		Handler:           chained,
		ReadTimeout:       opts.ReadTimeout,
		ReadHeaderTimeout: opts.ReadHeaderTimeout,
		WriteTimeout:      opts.WriteTimeout,
		IdleTimeout:       opts.IdleTimeout,
	}
	return srv, nil
}

// Addr reports the bound address (useful with port 0 in tests).
func (s *Server) Addr() net.Addr { return s.listener.Addr() }

// Run serves until ctx is cancelled, then drains in-flight requests within
// the shutdown timeout. A clean drain returns nil.
func (s *Server) Run(ctx context.Context) error {
	serveErr := make(chan error, 1)
	go func() {
		if err := s.http.Serve(s.listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	s.draining.Store(true)
	// Keep the listener open while endpoint removal propagates. Request
	// contexts remain independent from the signal context during this delay.
	timer := time.NewTimer(s.drainDelay)
	defer timer.Stop()
	select {
	case err := <-serveErr:
		return err
	case <-timer.C:
	}
	drain, cancel := context.WithTimeout(context.Background(), s.shutdown)
	defer cancel()
	if err := s.http.Shutdown(drain); err != nil {
		return fmt.Errorf("httpserver: shutdown: %w", err)
	}
	return <-serveErr
}

// NewRouter returns the router composition roots register routes on, with
// access logging and recovery for matched routes plus explicit handlers so
// unmatched probes and method mismatches are logged instead of silent.
func NewRouter(logger *telemetry.Logger) Router {
	r := chi.NewRouter()
	r.Use(privateAccessLog(logger), accessLog(logger), recoverer(logger))
	r.NotFound(unmatched(logger, http.StatusNotFound))
	r.MethodNotAllowed(unmatched(logger, http.StatusMethodNotAllowed))
	return r
}

func unmatched(logger *telemetry.Logger, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		responseStatus := status
		private := orgapi.IsOrganizationPath(r.URL.Path)
		if private {
			responseStatus = http.StatusNotFound
		}
		if !private {
			logger.Request(r.Context(), r.Method, routeTemplate(r), responseStatus, 0)
		}
		if private {
			orgapi.WriteError(w, r, orgapi.NotFound)
			return
		}
		http.Error(w, http.StatusText(responseStatus), responseStatus)
	}
}

const requestIDHeader = "X-Request-ID"

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		private := orgapi.IsOrganizationPath(r.URL.Path)
		if private || !safeRequestID(id) {
			id = newRequestID()
		}
		r.Header.Set(requestIDHeader, id)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set(requestIDHeader, id)
		ctx := telemetry.ContextWithRequest(r.Context(), id)
		if private {
			ctx = telemetry.ContextWithServerRequest(r.Context(), id)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (w *statusRecorder) WriteHeader(status int) {
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.written {
		return
	}
	w.status = status
	w.written = true
	w.ResponseWriter.WriteHeader(status)
}
func (w *statusRecorder) Write(body []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

// Unwrap exposes the underlying writer to http.ResponseController, so
// streaming handlers can flush and set per-write deadlines through it.
func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statusRecorder) FlushError() error {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func routeTemplate(r *http.Request) string {
	if routeCtx := chi.RouteContext(r.Context()); routeCtx != nil {
		if pattern := routeCtx.RoutePattern(); pattern != "" {
			return pattern
		}
	}
	return "unmatched"
}

func accessLog(logger *telemetry.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if orgapi.IsOrganizationPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			start := time.Now()
			// Deferred: a cut answer is a request too.
			defer func() {
				logger.Request(r.Context(), r.Method, routeTemplate(r), rec.status, time.Since(start))
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

// ownCode is the module path of this repository in a function name.
const ownCode = "github.com/AlexandreZanata/brazil-fuel-prices/backend/"

// panicFrames returns the first functions of this repository below the panic
// of the calling deferred function.
func panicFrames() []string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	var own []string
	for crashed := false; len(own) < 4; {
		frame, more := frames.Next()
		if frame.Function == "runtime.gopanic" {
			crashed, own = true, nil
		} else if name, ok := strings.CutPrefix(frame.Function, ownCode); ok && crashed {
			own = append(own, fmt.Sprintf("%s %s:%d", name, filepath.Base(frame.File), frame.Line))
		}
		if !more {
			break
		}
	}
	return own
}

func recoverer(logger *telemetry.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &statusRecorder{ResponseWriter: w}
			defer func() {
				if recovered := recover(); recovered != nil {
					if recovered == http.ErrAbortHandler {
						panic(recovered)
					}
					logger.Panic(r.Context(), r.Method, routeTemplate(r), fmt.Sprintf("%T", recovered), panicFrames())
					if rec.written {
						// Half an answer left already: cut it, so nobody takes it for a whole one.
						panic(http.ErrAbortHandler)
					}
					if orgapi.IsOrganizationPath(r.URL.Path) {
						orgapi.WriteError(w, r, orgapi.Unavailable)
						return
					}
					http.Error(w, http.StatusText(http.StatusInternalServerError),
						http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

// WarnSlow records a warning for each request that takes longer than limit.
// expected selects requests that are long by nature, such as a live stream or
// a file on its way. Mount it on the router, where the template is known.
func WarnSlow(logger *telemetry.Logger, limit time.Duration, expected func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			start := time.Now()
			next.ServeHTTP(rec, r)
			if elapsed := time.Since(start); elapsed > limit && !expected(r) {
				logger.Slow(r.Context(), r.Method, routeTemplate(r), rec.status, elapsed)
			}
		})
	}
}

// AnswerExpired answers for a handler that stopped without a word when the
// request ran out of time; net/http would send an empty 200. Mount it inside
// the middleware that records the status.
func AnswerExpired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// The clock decides and not only the context: a handler may have ended
		// on a derived context, whose timer fires a moment before this one.
		deadline, bounded := r.Context().Deadline()
		if rec.written || !bounded || time.Now().Before(deadline) || errors.Is(r.Context().Err(), context.Canceled) {
			return
		}
		if orgapi.IsOrganizationPath(r.URL.Path) {
			orgapi.WriteError(w, r, orgapi.Unavailable)
			return
		}
		w.Header().Set("Retry-After", "5")
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "request.timeout", "the server took too long, try again shortly", nil)
	})
}

func safeRequestID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
