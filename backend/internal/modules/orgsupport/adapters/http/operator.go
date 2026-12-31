package http

import (
	"errors"
	"net/http"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type AdminHandler struct {
	Admin   *adminhttp.Handler
	Service app.Operator
}
type endpoint struct {
	AdminHandler
	action string
}

func (h AdminHandler) RegisterRoutes(router chi.Router) {
	const base = "/v1/admin/organizations/{org_id}/support/"
	router.Method(http.MethodPost, base+"request", endpoint{h, app.RequestAction})
	router.Method(http.MethodPost, base+"read", endpoint{h, app.ViewAction})
}
func (h endpoint) AdminOrganizationRule() orgapi.AdminOrganizationRule {
	return orgapi.AdminOrganizationRule{Action: h.action, Cookie: true, CSRF: true, Fresh: h.action == app.RequestAction, RequireRevision: true, RequireReason: true, Success: 200}
}
func (h endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	session, ok := adminhttp.SessionFromContext(r.Context())
	if !ok || len(r.CookiesNamed("__Host-abv_admin")) != 1 || len(r.Header.Values("Authorization")) != 0 {
		refused(w, r, auth.ErrUnauthorized)
		return
	}
	if len(r.Header.Values("Origin")) != 1 || len(r.Header.Values("X-Admin-CSRF")) != 1 || len(r.Header.Values("Idempotency-Key")) > 1 {
		refused(w, r, auth.ErrCSRF)
		return
	}
	raw := chi.URLParam(r, "org_id")
	id, e := kernel.ParseOrgID(raw)
	if e != nil || raw != id.String() || r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Content-Type")) != 1 {
		refused(w, r, auth.ErrInvalid)
		return
	}
	scope, e := kernel.NewOrgScope(id)
	if e != nil {
		refused(w, r, auth.ErrInvalid)
		return
	}
	var in app.OperatorInput
	m, ok := h.Admin.PrepareMutation(w, r, session, h.action, "organization", raw, &in)
	if !ok {
		return
	}
	m.Reason = in.Reason
	result, e := h.Service.Inspect(r.Context(), scope, m, in)
	if e != nil {
		refused(w, r, e)
		return
	}
	w.Header().Del("ETag")
	h.Admin.FinishMutation(w, r, result, nil, false)
}
func refused(w http.ResponseWriter, r *http.Request, err error) {
	status, code := 503, "support.unavailable"
	switch {
	case errors.Is(err, auth.ErrUnauthorized), errors.Is(err, auth.ErrDenied):
		status, code = 401, "admin.denied"
	case errors.Is(err, auth.ErrSignInAge):
		status, code = 403, "admin.sign-in-required"
	case errors.Is(err, auth.ErrCSRF):
		status, code = 403, "admin.csrf"
	case errors.Is(err, auth.ErrForbidden):
		// The permission was withdrawn while the request ran.
		status, code = 403, "admin.forbidden"
	case errors.Is(err, auth.ErrInvalid):
		status, code = 400, "admin.invalid"
	case errors.Is(err, auth.ErrConflict), errors.Is(err, d.ErrConflict):
		status, code = 409, "support.conflict"
	case errors.Is(err, d.ErrInvalid):
		status, code = 422, "support.invalid"
	case errors.Is(err, d.ErrDenied), errors.Is(err, org.ErrNotFound):
		status, code = 404, "support.not-found"
	default:
		httpapi.NoteFailure(r.Context(), err)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Del("ETag")
	httpapi.WriteError(w, r, status, code, "Support request refused", nil)
}
