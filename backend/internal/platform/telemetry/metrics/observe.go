package metrics

import (
	"context"
	"net/http"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/go-chi/chi/v5"
)

// Request label vocabularies. Method comes from the wire (bounded HTTP
// verbs); route comes from the chi route template (never the raw path,
// so IDs cannot become label values); class buckets the status code.
// Observe returns chi middleware counting requests and seconds by
// method, route template and status class. Unknown methods fold into
// OTHER so a novel verb cannot mint series.
// Each hook receives the same method, route template and final status
// after the handler returns; hooks never see the raw path.
func Observe(reg *Registry, requests, seconds *Counter, hooks ...func(method, route string, status int)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			timing := &RequestTime{}
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, timing: timing}
			start := time.Now()
			crashed := true
			// Deferred: a handler that panics is a 5xx too.
			defer func() {
				if crashed && !rec.written {
					rec.status = http.StatusInternalServerError
				}
				method := telemetry.HTTPMethod(r.Method)
				route := "unmatched"
				if ctx := chi.RouteContext(r.Context()); ctx != nil {
					if pattern := ctx.RoutePattern(); pattern != "" {
						route = pattern
					}
				}
				timing.Add(total, time.Since(start))
				reg.stages.record(r.URL.Path, timing)
				labels := map[string]string{"method": method, "route": route, "class": statusClass(rec.status)}
				_ = requests.Inc(reg, labels)
				_ = seconds.Add(reg, time.Since(start).Seconds(), labels)
				for _, hook := range hooks {
					hook(method, route, rec.status)
				}
			}()
			next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), timingKey{}, timing)))
			crashed = false
		})
	}
}

func statusClass(status int) string {
	switch {
	case status >= 200 && status < 300:
		return "2xx"
	case status >= 400 && status < 500:
		return "4xx"
	case status >= 500 && status < 600:
		return "5xx"
	default:
		return "other"
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
	timing  *RequestTime
}

func (w *statusRecorder) WriteHeader(status int) {
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.written {
		return
	}
	started := time.Now()
	defer func() { w.timing.Add(response, time.Since(started)) }()
	w.status = status
	w.written = true
	w.ResponseWriter.WriteHeader(status)
}
func (w *statusRecorder) Write(body []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	started := time.Now()
	defer func() { w.timing.Add(response, time.Since(started)) }()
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
	started := time.Now()
	defer func() { w.timing.Add(response, time.Since(started)) }()
	return http.NewResponseController(w.ResponseWriter).Flush()
}
