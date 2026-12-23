// Package http exposes Revendas account actions and unlisted buyer links.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"time"

	store "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendas/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendas/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendasbilling/adapters"
	plan "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendasbilling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	Store    store.Store
	Sales    bool
	Billing  *billing.Service
	Validate func(context.Context, string, string) (string, error)
	Logout   func(context.Context, string) error
}
type Proof struct {
	Family string `json:"family_id"`
	Access string `json:"access_token"`
}

func (h Handler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/revendas/catalog", func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, map[string]any{"sales": h.Sales && h.Billing != nil, "amount_centavos": plan.Price}, nil)
	})
	r.Get("/v1/revendas/proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		result, err := h.Store.Read(r.Context(), chi.URLParam(r, "id"))
		respond(w, r, result, err)
	})
	for _, op := range []string{"status", "proposals", "revoke", "checkout", "portal", "logout"} {
		r.Post("/v1/revendas/"+op, h.private(op))
	}
}

func refuse(w http.ResponseWriter, r *http.Request, status int) {
	httpapi.WriteError(w, r, status, "revendas.refused", "request refused", nil)
}
func respond(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		status := http.StatusServiceUnavailable
		switch {
		case errors.Is(err, store.ErrInvalid):
			status = http.StatusBadRequest
		case errors.Is(err, store.ErrMissing):
			status = http.StatusNotFound
		case errors.Is(err, store.ErrInactive):
			status = http.StatusForbidden
		case errors.Is(err, store.ErrBrand), errors.Is(err, billing.ErrConflict):
			status = http.StatusConflict
		}
		refuse(w, r, status)
		return
	}
	raw, err := json.Marshal(body)
	if err != nil {
		refuse(w, r, 503)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", raw)
}
func iso(v time.Time) string {
	if v.IsZero() {
		return ""
	}
	return v.UTC().Format(time.RFC3339)
}

func (h Handler) private(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != "https://abastevo.com.br" {
			refuse(w, r, 403)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || len(r.Header.Values("Content-Type")) != 1 || media != "application/json" || r.URL.RawQuery != "" || r.URL.ForceQuery {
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
		var issue struct {
			Proof
			domain.Draft
		}
		var remove struct {
			Proof
			ID string `json:"id"`
		}
		switch op {
		case "proposals":
			err = httpapi.DecodeJSON(raw, &issue)
			proof = issue.Proof
		case "revoke":
			err = httpapi.DecodeJSON(raw, &remove)
			proof = remove.Proof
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
			dash, err := h.Store.Status(ctx, owner)
			st := dash.Subscription
			respond(w, r, map[string]any{"active": st.Active, "cancelling": st.Cancelling, "can_manage": st.CanManage, "state": st.State, "start": iso(st.Start), "end": iso(st.End), "brand": dash.Brand, "proposals": dash.Proposals}, err)
		case "proposals":
			v, err := h.Store.Publish(ctx, owner, issue.Draft)
			respond(w, r, v, err)
		case "revoke":
			if err := h.Store.Revoke(ctx, owner, remove.ID); err != nil {
				respond(w, r, nil, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "logout":
			if err := h.Logout(ctx, proof.Family); err != nil {
				refuse(w, r, 503)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "checkout", "portal":
			if h.Billing == nil {
				refuse(w, r, 503)
				return
			}
			action := h.Billing.Portal
			if op == "checkout" {
				action = h.Billing.Checkout
			}
			link, err := action(ctx, owner)
			respond(w, r, map[string]string{"url": link}, err)
		}
	}
}
