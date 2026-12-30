// Package http handles the same-origin web session and the Mercado Pro allowance.
package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

type budget func(*http.Request) (time.Duration, error)

func admitted(w http.ResponseWriter, r *http.Request, spend budget) bool {
	if spend == nil {
		refuse(w, r, 503, "unavailable")
		return false
	}
	after, err := spend(r)
	if err != nil {
		refuse(w, r, 503, "unavailable")
		return false
	}
	if after > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((after+time.Second-1)/time.Second)))
		refuse(w, r, 429, "rate-limit")
		return false
	}
	return true
}

type Handler struct {
	AnalysisBudget, PaymentBudget budget
	Sales                         bool
	Service                       *billing.Service
	Validate                      func(context.Context, string, string) (string, error)
	Logout                        func(context.Context, string) error
}

type proof struct {
	Family string `json:"family_id"`
	Access string `json:"access_token"`
}

func (h Handler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/market/pro/catalog", h.catalog)
	r.Post("/v1/market/pro/webhook", h.Service.Webhook)
	for _, op := range []string{"status", "checkout", "portal", "logout"} {
		r.Post("/v1/market/pro/"+op, h.private(op))
	}
}

func refuse(w http.ResponseWriter, r *http.Request, code int, kind string) {
	httpapi.WriteError(w, r, code, "market-pro."+kind, "request refused", nil)
}

func failure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrQuota):
		refuse(w, r, 429, "quota")
	case errors.Is(err, domain.ErrRate):
		w.Header().Set("Retry-After", "60")
		refuse(w, r, 429, "rate-limit")
	case errors.Is(err, domain.ErrConflict):
		refuse(w, r, 409, "conflict")
	default:
		refuse(w, r, 503, "unavailable")
	}
}

func reply(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		failure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", b)
}

func (h Handler) catalog(w http.ResponseWriter, r *http.Request) {
	reply(w, r, map[string]any{"sales": h.Sales, "amount_centavos": domain.Price, "currency": "BRL", "interval": "month", "free_limit": domain.FreeLimit})
}

func allowed(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != "https://abastevo.com.br" {
		refuse(w, r, 403, "origin")
		return false
	}
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Method != http.MethodPost || err != nil || typ != "application/json" || len(r.Header.Values("Content-Type")) != 1 || r.URL.RawQuery != "" {
		refuse(w, r, 400, "request")
		return false
	}
	return true
}

func (h Handler) owner(w http.ResponseWriter, r *http.Request, p proof) string {
	if p.Family == "" || p.Access == "" || len(p.Family) > 64 || len(p.Access) > 4096 {
		refuse(w, r, 401, "session")
		return ""
	}
	owner, err := h.Validate(r.Context(), p.Family, p.Access)
	if errors.Is(err, httpapi.ErrProofUnavailable) {
		failure(w, r, err)
		return ""
	}
	if err != nil || owner == "" {
		refuse(w, r, 401, "session")
		return ""
	}
	return owner
}

func (h Handler) private(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		b, err := httpapi.ReadBody(r, 4096)
		if errors.Is(err, httpapi.ErrBodyTooLarge) {
			refuse(w, r, 413, "size")
			return
		}
		var p proof
		if err != nil || httpapi.DecodeJSON(b, &p) != nil || p.Family == "" || p.Access == "" {
			refuse(w, r, 400, "request")
			return
		}
		id := h.owner(w, r, p)
		if id == "" {
			return
		}
		if (op == "checkout" || op == "portal") && !admitted(w, r, h.PaymentBudget) {
			return
		}
		ctx := r.Context()
		var url string
		switch op {
		case "status":
			status, err := h.Service.Status(ctx, id)
			if err != nil {
				failure(w, r, err)
				return
			}
			reply(w, r, status)
			return
		case "logout":
			if err := h.Logout(ctx, p.Family); err != nil {
				failure(w, r, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case "checkout":
			url, err = h.Service.Checkout(ctx, id)
		case "portal":
			url, err = h.Service.Portal(ctx, id)
		}
		if err != nil {
			failure(w, r, err)
			return
		}
		reply(w, r, map[string]string{"url": url})
	}
}

type queryKey struct{}

// WithQuery takes the normalized bytes from the trusted, validating handler.
// A header or arbitrary client idempotency key cannot stand in for this digest.
func WithQuery(r *http.Request, canonical []byte) *http.Request {
	if len(canonical) == 0 {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), queryKey{}, domain.Query(r.URL.Path, canonical)))
}

type buffered struct {
	header http.Header
	code   int
	bytes.Buffer
}

func (b *buffered) Header() http.Header { return b.header }
func (b *buffered) WriteHeader(code int) {
	if b.code == 0 {
		b.code = code
	}
}
func (b *buffered) Write(p []byte) (int, error) { b.WriteHeader(200); return b.Buffer.Write(p) }

// Guard buffers only the in-memory result, releasing it after the usage
// transaction commits. A failed analysis does not debit the free allowance.
func (h Handler) Guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values("X-Abastevo-Family")) != 1 {
			refuse(w, r, 401, "session")
			return
		}
		id := h.owner(w, r, proof{Family: r.Header.Get("X-Abastevo-Family"), Access: token})
		if id == "" {
			return
		}
		query, ok := r.Context().Value(queryKey{}).([]byte)
		if !ok || len(query) != 32 {
			refuse(w, r, 400, "query")
			return
		}
		if !admitted(w, r, h.AnalysisBudget) {
			return
		}
		pending := &buffered{header: make(http.Header)}
		err := h.Service.Analyze(r.Context(), id, query, func() bool {
			next.ServeHTTP(pending, r)
			return pending.code >= 200 && pending.code < 300
		})
		if err != nil {
			failure(w, r, err)
			return
		}
		if pending.code == 0 {
			refuse(w, r, 503, "unavailable")
			return
		}
		for name, v := range pending.header {
			w.Header()[name] = v
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(pending.code)
		_, _ = w.Write(pending.Bytes())
	})
}
