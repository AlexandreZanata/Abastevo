package http

import (
	"cmp"
	"encoding/json"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// OwnerOverviewPath is not /v1/admin/overview: that one counts the work that
// waits for any employee (BUC-BO-07), this one belongs to the owner.
const OwnerOverviewPath = "/v1/admin/owner-overview"

type Traffic struct {
	Recorder      *application.Recorder
	Region        func(*http.Request) string
	originRefused func(string)
}

// ObserveOriginRefusals installs the private counter before routes capture Traffic.
func (t *Traffic) ObserveOriginRefusals(reg *metrics.Registry) error {
	counter, err := reg.Counter("web_origin_refused_total", "Website events refused by the origin check.", "reason")
	if err != nil {
		return err
	}
	t.originRefused = func(reason string) {
		_ = counter.Inc(reg, map[string]string{"reason": reason})
	}
	return nil
}

func (t Traffic) state(r *http.Request) string {
	if t.Region != nil && r.Header.Get("DNT") != "1" && r.Header.Get("Sec-GPC") != "1" {
		if code := t.Region(r); domain.State(code) {
			return code
		}
	}
	return "unknown"
}
func (t Traffic) AccountCreated(r *http.Request) {
	t.Recorder.Count(domain.Step("accounts:" + t.state(r)))
}

// Measure only public API route templates. No health probes, analytics,
// webhook callbacks or admin actions are part of public request volume.
func (t Traffic) Measure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		// Deferred: a handler that panics is a 5xx too. The panic goes on to the
		// recoverer. ErrAbortHandler cuts the connection on purpose.
		defer func() {
			crash := recover()
			if crash == nil {
				t.count(r, rec.Status(), true)
				return
			}
			if crash != http.ErrAbortHandler {
				t.count(r, cmp.Or(rec.Status(), http.StatusInternalServerError), false)
			}
			panic(crash)
		}()
		next.ServeHTTP(rec, r)
	})
}

func (t Traffic) count(r *http.Request, status int, finished bool) {
	ctx := chi.RouteContext(r.Context())
	if ctx == nil {
		return
	}
	route := ctx.RoutePattern()
	if route == "" && status >= 500 {
		// Refused before routing. The path only says whether the address is
		// public; it is never kept.
		route = r.URL.Path
	}
	if !publicAPI(route) {
		return
	}
	t.Recorder.Count(domain.Step("requests:" + t.state(r)))
	if status >= 500 {
		t.Recorder.Count("errors_5xx")
	}
	if finished && status >= 200 && status < 300 && r.Method == http.MethodPost {
		switch route {
		case "/v1/pauta/checkout":
			t.Recorder.Count("checkouts")
		case "/v1/pauta/edition":
			t.Recorder.Count("editions")
		}
	}
}

func publicAPI(path string) bool {
	return strings.HasPrefix(path, "/v1/") && !strings.HasPrefix(path, "/v1/admin/") && path != "/v1/usage/web" && !strings.Contains(path, "webhook") &&
		path != "/v1/premium/provider-notifications" && path != "/v1/premium/ad-rewards/verify"
}

// Only fixed reasons reach the private counter. An empty reason admits the event.
func webOriginRefusal(origins []string) string {
	switch {
	case len(origins) == 0:
		return "missing"
	case len(origins) > 1:
		return "multiple"
	case origins[0] == "https://abastevo.com.br":
		return ""
	case origins[0] == "null":
		return "opaque"
	default:
		return "other"
	}
}

func (t Traffic) Web(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if reason := webOriginRefusal(r.Header.Values("Origin")); reason != "" {
		if t.originRefused != nil {
			t.originRefused(reason)
		}
		w.WriteHeader(403)
		return
	}
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || r.URL.RawQuery != "" {
		w.WriteHeader(400)
		return
	}
	raw, err := httpapi.ReadBody(r, 256)
	var input struct {
		Event string `json:"event"`
		Page  string `json:"page"`
	}
	if err != nil || httpapi.DecodeJSON(raw, &input) != nil || !domain.WebEvent(input.Event, input.Page) {
		w.WriteHeader(400)
		return
	}
	if r.Header.Get("DNT") != "1" && r.Header.Get("Sec-GPC") != "1" {
		t.Recorder.Count(domain.Step(input.Event + ":" + input.Page))
		if input.Event == "visit" {
			t.Recorder.Count(domain.Step("visits:" + t.state(r)))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func Overview(d application.Dashboard) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		days := domain.DefaultReportDays
		if v, ok := r.URL.Query()["days"]; ok {
			n, err := strconv.Atoi(v[0])
			if len(v) != 1 || err != nil || n < 1 || n > domain.MaxReportDays {
				writeError(w, r, 400, "usage.invalid")
				return
			}
			days = n
		}
		v, err := d.Report(r.Context(), days)
		if err != nil {
			unavailable(w, r, err)
			return
		}
		raw, err := json.Marshal(v)
		if err != nil {
			unavailable(w, r, err)
			return
		}
		httpapi.WriteJSON(w, r, http.StatusOK, "no-store", raw)
	}
}
