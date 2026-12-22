// Package http exposes a public survey and authenticated Pauta operations.
package http

import (
	"context"
	"encoding/json"
	"errors"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/domain"
	referral "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters/http"
	affiliate "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/adapters"
	plan "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
	"mime"
	"net/http"
	"time"
)

type Handler struct {
	Service  *app.Service
	Origin   string
	Validate func(context.Context, string, string) (string, error)
	Logout   func(context.Context, string) error
}
type Proof struct {
	Family string `json:"family_id"`
	Access string `json:"access_token"`
}

func (h Handler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/pauta/catalog", h.catalog)
	for _, op := range []string{"status", "edition", "checkout", "portal", "logout"} {
		r.Post("/v1/pauta/"+op, h.private(op))
	}
}
func refuse(w http.ResponseWriter, r *http.Request, status int) {
	httpapi.WriteError(w, r, status, "pauta.refused", "request refused", nil)
}
func respond(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		status := http.StatusServiceUnavailable
		switch {
		case errors.Is(err, domain.ErrScope), errors.Is(err, billing.ErrConflict):
			status = http.StatusConflict
		case errors.Is(err, domain.ErrInvalid), errors.Is(err, affiliate.ErrInvalid):
			status = http.StatusBadRequest
		case errors.Is(err, domain.ErrInactive):
			status = http.StatusForbidden
		}
		refuse(w, r, status)
		return
	}
	raw, err := json.Marshal(body)
	if err != nil {
		refuse(w, r, http.StatusServiceUnavailable)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", raw)
}
func (h Handler) catalog(w http.ResponseWriter, r *http.Request) {
	cities, err := h.Service.Catalog(r.Context())
	respond(w, r, map[string]any{"sales": h.Service.Sales && h.Service.Billing != nil && len(cities) > 0, "affiliates": h.Service.Affiliates, "amount_centavos": plan.Price, "cities": cities}, err)
}
func iso(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
func (h Handler) private(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.Origin == "" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != h.Origin {
			refuse(w, r, 403)
			return
		}
		typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || typ != "application/json" || r.URL.RawQuery != "" {
			refuse(w, r, 400)
			return
		}
		raw, err := httpapi.ReadBody(r, 4096)
		if errors.Is(err, httpapi.ErrBodyTooLarge) {
			refuse(w, r, 413)
			return
		}
		if err != nil {
			refuse(w, r, 400)
			return
		}
		var proof Proof
		purchase := struct {
			Proof
			Code string `json:"code"`
		}{}
		issue := struct {
			Proof
			app.Request
		}{}
		switch op {
		case "checkout":
			err = httpapi.DecodeJSON(raw, &purchase)
			proof = purchase.Proof
		case "edition":
			err = httpapi.DecodeJSON(raw, &issue)
			proof = issue.Proof
		default:
			err = httpapi.DecodeJSON(raw, &proof)
		}
		if err != nil || proof.Family == "" || proof.Access == "" {
			refuse(w, r, 400)
			return
		}
		ctx := r.Context()
		owner, err := h.Validate(ctx, proof.Family, proof.Access)
		if errors.Is(err, httpapi.ErrProofUnavailable) {
			refuse(w, r, 503)
			return
		}
		if err != nil || owner == "" {
			refuse(w, r, 401)
			return
		}
		switch op {
		case "status":
			st, sel, err := h.Service.Status(ctx, owner)
			respond(w, r, map[string]any{"active": st.Active, "cancelling": st.Cancelling, "can_manage": st.CanManage, "state": st.State, "start": iso(st.Start), "end": iso(st.End), "brand": sel.Brand, "cities": sel.Cities}, err)
		case "logout":
			if err := h.Logout(ctx, proof.Family); err != nil {
				refuse(w, r, 503)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "edition":
			result, err := h.Service.Edition(ctx, owner, issue.Request)
			respond(w, r, result, err)
		case "checkout":
			var code string
			if h.Service.Affiliates {
				if cookie, err := r.Cookie(referral.CookieName); err == nil {
					code = cookie.Value
				}
			} else if purchase.Code != "" {
				refuse(w, r, 400)
				return
			}
			u, err := h.Service.Checkout(ctx, owner, purchase.Code, code)
			respond(w, r, map[string]string{"url": u}, err)
		case "portal":
			u, err := h.Service.Portal(ctx, owner)
			respond(w, r, map[string]string{"url": u}, err)
		}
	}
}
