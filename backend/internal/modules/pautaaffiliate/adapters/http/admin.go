// Package http serves the guarded Pauta administrative API and opt-in
// referral cookie. Billing endpoints authenticate buyers separately.
package http

import (
	"encoding/json"
	"net/http"
	"net/url"

	guard "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

const adminPath = "/v1/admin/pauta/affiliates"

type Admin struct {
	Guard   *guard.Handler
	Enabled bool
}

// RegisterRoutes is mounted inside the same AdminMiddleware as /admin/usage.
func (h Admin) RegisterRoutes(r chi.Router) {
	if h.Guard == nil || !h.Guard.Service.Enabled() {
		return
	}
	r.Get(adminPath, h.list)
	r.Post(adminPath, h.change)
}

func (h Admin) service() app.Service {
	return app.Service{Enabled: h.Enabled, Admin: h.Guard.Service.Store, Partners: adapters.Store{Enabled: h.Enabled}}
}

func (h Admin) reject(w http.ResponseWriter, r *http.Request, err error) {
	h.Guard.FinishMutation(w, r, admin.MutationResult{}, err, false)
}

func (h Admin) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := guard.SessionFromContext(r.Context()); !ok {
		h.reject(w, r, auth.ErrUnauthorized)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	live := query.Get("live")
	if err != nil || len(query["live"]) > 1 || len(query["after"]) > 1 || (live != "" && live != "true" && live != "false") {
		h.reject(w, r, auth.ErrInvalid)
		return
	}
	page, err := h.service().List(r.Context(), query.Get("after"), live != "false")
	if err != nil {
		h.reject(w, r, err)
		return
	}
	raw, err := json.Marshal(page)
	if err != nil {
		h.reject(w, r, auth.ErrUnavailable)
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", raw)
}

func (h Admin) change(w http.ResponseWriter, r *http.Request) {
	if !h.Enabled {
		h.reject(w, r, auth.ErrNotFound)
		return
	}
	session, ok := guard.SessionFromContext(r.Context())
	if !ok {
		h.reject(w, r, auth.ErrUnauthorized)
		return
	}
	var dto struct {
		Code      string `json:"code"`
		PartnerID string `json:"partner_id"`
		BPS       int32  `json:"bps"`
		Active    *bool  `json:"active"`
		Revision  *int64 `json:"revision"`
		Reason    string `json:"reason"`
	}
	m, ok := h.Guard.PrepareMutation(w, r, session, "admin.pauta.affiliate", "pauta_affiliate", "", &dto)
	if !ok {
		return
	}
	if dto.Active == nil || dto.Revision == nil {
		h.reject(w, r, auth.ErrInvalid)
		return
	}
	m.Reason = dto.Reason
	result, err := h.service().Change(r.Context(), m, app.Partner{Code: dto.Code, PartnerID: dto.PartnerID, BPS: dto.BPS, Active: *dto.Active, Revision: *dto.Revision})
	h.Guard.FinishMutation(w, r, result, err, false)
}
