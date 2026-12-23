package http

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// DeveloperHandler exposes the authenticated self-service control plane used
// by /developers/console/ (mirrors Revendas Origin + proof semantics).
type DeveloperHandler struct {
	Store             *adapters.Store
	Billing           *adapters.BillingService
	PortalOrigin      string
	FreeSignupEnabled bool
	Validate          func(context.Context, string, string) (string, error)
	Logout            func(context.Context, string) error
	// Limiter bounds the portal calls of one account; nil sets no bound.
	Limiter *adapters.TokenBucket
}

// A person opening the portal and managing keys stays far below this.
const (
	developerPerMin = 60
	developerBurst  = 30
)

type devProof struct {
	Family string `json:"family_id"`
	Access string `json:"access_token"`
}

func (h DeveloperHandler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/developer/terms", func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(map[string]any{
			"version": domain.TermsVersion,
			"sha256":  domain.TermsDigest(),
			"text":    domain.TermsTextPTBR,
		})
		httpapi.WriteJSON(w, r, http.StatusOK, "public, max-age=300", body)
	})
	r.Get("/v1/developer/billing/catalog", func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(map[string]any{
			"sales":       h.Billing != nil && h.Billing.SalesEnabled(),
			"free_signup": h.FreeSignupEnabled,
			"plans":       domain.Catalog(),
		})
		httpapi.WriteJSON(w, r, http.StatusOK, "no-store", body)
	})
	for _, op := range []string{
		"workspace/read", "workspace/create",
		"keys/list", "keys/issue", "keys/rotate", "keys/revoke", "keys/allowlist",
		"usage/read",
		"billing/status", "billing/checkout", "billing/portal",
		"logout",
	} {
		r.Post("/v1/developer/"+op, h.private(op))
	}
	if h.Billing != nil {
		r.Post("/v1/developer/billing/webhook", h.Billing.Webhook)
	} else {
		r.Post("/v1/developer/billing/webhook", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		})
	}
}

func devRefuse(w http.ResponseWriter, r *http.Request, status int, code string) {
	httpapi.WriteError(w, r, status, code, "request refused", nil)
}

func devRespond(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		status, code := http.StatusServiceUnavailable, "developer.unavailable"
		switch {
		case errors.Is(err, domain.ErrInvalidKey), errors.Is(err, domain.ErrInvalidTerms):
			status, code = http.StatusBadRequest, "developer.invalid_input"
		case errors.Is(err, adapters.ErrWorkspaceNotFound), errors.Is(err, domain.ErrKeyDenied):
			status, code = http.StatusNotFound, "developer.not_found"
		case errors.Is(err, adapters.ErrWorkspaceExists), errors.Is(err, domain.ErrKeyConflict), errors.Is(err, adapters.ErrBillingConflict):
			status, code = http.StatusConflict, "developer.conflict"
		case errors.Is(err, adapters.ErrAllowlistNotInPlan), errors.Is(err, adapters.ErrKeyLimitReached), errors.Is(err, adapters.ErrWorkspaceClosed), errors.Is(err, domain.ErrScopeDenied):
			status, code = http.StatusForbidden, "developer.forbidden"
		}
		devRefuse(w, r, status, code)
		return
	}
	raw, err := json.Marshal(body)
	if err != nil {
		devRefuse(w, r, http.StatusServiceUnavailable, "developer.unavailable")
		return
	}
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", raw)
}

func (h DeveloperHandler) private(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		expectedOrigin := h.PortalOrigin
		if expectedOrigin == "" {
			expectedOrigin = "https://abastevo.com.br"
		}
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != expectedOrigin {
			devRefuse(w, r, http.StatusForbidden, "developer.origin_refused")
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || len(r.Header.Values("Content-Type")) != 1 || media != "application/json" || r.URL.RawQuery != "" || r.URL.ForceQuery {
			devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
			return
		}
		raw, err := httpapi.ReadBody(r, 8192)
		if errors.Is(err, httpapi.ErrBodyTooLarge) {
			devRefuse(w, r, http.StatusRequestEntityTooLarge, "developer.too_large")
			return
		}
		if err != nil {
			devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
			return
		}
		var base devProof
		if err := json.Unmarshal(raw, &base); err != nil || base.Family == "" || base.Access == "" {
			devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
			return
		}
		if h.Validate == nil {
			devRefuse(w, r, http.StatusServiceUnavailable, "developer.unavailable")
			return
		}
		accountID, err := h.Validate(r.Context(), base.Family, base.Access)
		if errors.Is(err, httpapi.ErrProofUnavailable) {
			devRefuse(w, r, http.StatusServiceUnavailable, "developer.unavailable")
			return
		}
		if err != nil || accountID == "" {
			devRefuse(w, r, http.StatusUnauthorized, "developer.unauthorized")
			return
		}
		if h.Limiter != nil {
			if d := h.Limiter.Allow(accountID, developerPerMin, developerBurst); !d.Allowed {
				w.Header().Set("Retry-After", strconv.Itoa(d.RetrySec))
				devRefuse(w, r, http.StatusTooManyRequests, "developer.rate_limited")
				return
			}
		}
		ctx := r.Context()
		switch op {
		case "logout":
			if h.Logout == nil || h.Logout(ctx, base.Family) != nil {
				devRefuse(w, r, http.StatusServiceUnavailable, "developer.unavailable")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "workspace/read":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			devRespond(w, r, ws, err)
		case "workspace/create":
			if !h.FreeSignupEnabled {
				devRefuse(w, r, http.StatusServiceUnavailable, "developer.signup_closed")
				return
			}
			var in struct {
				devProof
				Name         string `json:"name"`
				CNPJ         string `json:"cnpj"`
				UseCase      string `json:"use_case"`
				TermsVersion string `json:"terms_version"`
				TermsSHA256  string `json:"terms_sha256"`
			}
			if httpapi.DecodeJSON(raw, &in) != nil {
				devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
				return
			}
			ws, err := h.Store.CreateWorkspace(ctx, accountID, in.Name, in.CNPJ, in.UseCase, in.TermsVersion, in.TermsSHA256)
			devRespond(w, r, ws, err)
		case "keys/list":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			keys, err := h.Store.ListKeys(ctx, ws.ID)
			devRespond(w, r, map[string]any{"keys": keys}, err)
		case "keys/issue":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			var in struct {
				devProof
				Label       string   `json:"label"`
				Scopes      []string `json:"scopes"`
				IPAllowlist []string `json:"ip_allowlist"`
				ExpiresDays int      `json:"expires_days"`
			}
			if httpapi.DecodeJSON(raw, &in) != nil {
				devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
				return
			}
			if len(in.Scopes) == 0 {
				in.Scopes = domain.DefaultScopes()
			}
			var exp time.Time
			if in.ExpiresDays > 0 {
				exp = time.Now().UTC().AddDate(0, 0, in.ExpiresDays)
			}
			meta, secret, err := h.Store.IssueKey(ctx, ws.ID, in.Label, in.Scopes, in.IPAllowlist, exp)
			devRespond(w, r, map[string]any{"key": meta, "bearer": secret}, err)
		case "keys/rotate":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			var in struct {
				devProof
				KeyID        string   `json:"key_id"`
				Label        string   `json:"label"`
				Scopes       []string `json:"scopes"`
				IPAllowlist  []string `json:"ip_allowlist"`
				OverlapHours int      `json:"overlap_hours"`
			}
			if httpapi.DecodeJSON(raw, &in) != nil {
				devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
				return
			}
			overlap := time.Now().UTC().Add(time.Duration(max(1, min(168, in.OverlapHours))) * time.Hour)
			meta, secret, err := h.Store.RotateKey(ctx, ws.ID, in.KeyID, in.Label, in.Scopes, in.IPAllowlist, overlap, time.Time{})
			devRespond(w, r, map[string]any{"key": meta, "bearer": secret}, err)
		case "keys/revoke":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			var in struct {
				devProof
				KeyID string `json:"key_id"`
			}
			if httpapi.DecodeJSON(raw, &in) != nil {
				devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
				return
			}
			if err := h.Store.RevokeKey(ctx, ws.ID, in.KeyID); err != nil {
				devRespond(w, r, nil, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "keys/allowlist":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			var in struct {
				devProof
				KeyID       string   `json:"key_id"`
				IPAllowlist []string `json:"ip_allowlist"`
			}
			if httpapi.DecodeJSON(raw, &in) != nil {
				devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
				return
			}
			if err := h.Store.UpdateKeyAllowlist(ctx, ws.ID, in.KeyID, in.IPAllowlist); err != nil {
				devRespond(w, r, nil, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "usage/read":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			u, err := h.Store.Usage(ctx, ws.ID)
			devRespond(w, r, u, err)
		case "billing/status":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			if h.Billing == nil {
				devRespond(w, r, map[string]any{"plan": ws.PlanCode, "state": "none", "active": false, "can_manage": false}, nil)
				return
			}
			st, err := h.Billing.StatusByWorkspace(ctx, ws.ID)
			devRespond(w, r, map[string]any{
				"plan": ws.PlanCode, "state": st.State, "active": st.Active,
				"cancelling": st.Cancelling, "can_manage": st.CanManage,
				"start": st.Start, "end": st.End,
			}, err)
		case "billing/checkout":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			if h.Billing == nil {
				devRefuse(w, r, http.StatusServiceUnavailable, "developer.unavailable")
				return
			}
			var in struct {
				devProof
				PlanCode string `json:"plan_code"`
			}
			if httpapi.DecodeJSON(raw, &in) != nil {
				devRefuse(w, r, http.StatusBadRequest, "developer.malformed")
				return
			}
			link, err := h.Billing.Checkout(ctx, ws.ID, accountID, in.PlanCode)
			devRespond(w, r, map[string]string{"url": link}, err)
		case "billing/portal":
			ws, err := h.Store.GetWorkspaceByAccount(ctx, accountID)
			if err != nil {
				devRespond(w, r, nil, err)
				return
			}
			if h.Billing == nil {
				devRefuse(w, r, http.StatusServiceUnavailable, "developer.unavailable")
				return
			}
			link, err := h.Billing.Portal(ctx, ws.ID)
			devRespond(w, r, map[string]string{"url": link}, err)
		}
	}
}
