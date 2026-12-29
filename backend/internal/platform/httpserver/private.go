package httpserver

import (
	"net/http"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// IsFiscalMachinePath keeps signed integrations in the private transport
// boundary without attaching the company browser session or its error schema.
func IsFiscalMachinePath(path string) bool {
	const prefix = "/v1/fiscal/organizations"
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func privatePath(path string) bool {
	return orgapi.IsOrganizationPath(path) || IsFiscalMachinePath(path)
}

// WriteFiscalFailure is the bounded machine response for requests stopped
// before their handler or by transport recovery. Never echo a request ID.
func WriteFiscalFailure(w http.ResponseWriter, status int) {
	var code string
	switch status {
	case http.StatusNotFound:
		code = "NOT_FOUND"
	case http.StatusTooManyRequests:
		code = "RATE_LIMITED"
	default:
		status, code = http.StatusServiceUnavailable, "UNAVAILABLE"
	}
	w.Header().Del("ETag")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"code":"` + code + `"}`))
}

func privateUnavailable(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case IsFiscalMachinePath(r.URL.Path):
		WriteFiscalFailure(w, http.StatusServiceUnavailable)
	case orgapi.IsOrganizationPath(r.URL.Path):
		orgapi.WriteError(w, r, orgapi.Unavailable)
	default:
		return false
	}
	return true
}

// Private context encloses access logging, recovery and every module callback.
// Only the transport-owned Request method can emit structured access fields.
func privateAccessLog(logger *telemetry.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !privatePath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			r = r.WithContext(telemetry.ContextWithPrivateRequest(r.Context()))
			rec := &statusRecorder{ResponseWriter: w, status: 200}
			start := time.Now()
			defer func() {
				logger.Request(r.Context(), r.Method, routeTemplate(r), rec.status, time.Since(start))
			}()
			next.ServeHTTP(rec, r)
		})
	}
}
