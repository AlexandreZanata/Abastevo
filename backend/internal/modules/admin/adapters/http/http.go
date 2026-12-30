// Package http exposes the administrative session surface. It owns cookie,
// CSRF, Origin, security headers, body caps and error mapping; no raw
// credential is ever logged or echoed.
package http

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	identity "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

const (
	cookieName        = "__Host-abv_admin"
	csrfHeader        = "X-Admin-CSRF"
	idempotencyHeader = "Idempotency-Key"
	maxBodyBytes      = 16 << 10
)

type Handler struct {
	Service      *app.Service
	Origin       string
	AllowedCIDRs []netip.Prefix
	ClientIP     func(*http.Request) (string, error)
	CursorSecret []byte
	// Pending counts the work that waits for each power (BUC-BO-07).
	Pending []PendingWork
	// CodeAsked, when set, learns that a login with the right key was asked for
	// the code of the second factor.
	CodeAsked func(*http.Request)
	// Failed, when set, learns the cause of an answer that could not be given,
	// for the log. Set it before the routes are mounted.
	Failed func(context.Context, Failure)
}

func (h Handler) RegisterRoutes(r chi.Router) {
	if h.Service == nil || !h.Service.Enabled() {
		return
	}
	r.Group(func(admin chi.Router) {
		admin.Use(h.securityHeaders, h.fence)
		admin.Post("/v1/admin/session", h.login)
		if h.Service.Team != nil {
			admin.Post("/v1/admin/team/accept", h.acceptInvite)
		}
		admin.Group(func(auth chi.Router) {
			auth.Use(h.RequireSession)
			auth.Get("/v1/admin/session", h.whoami)
			auth.Delete("/v1/admin/session", h.logout)
			auth.Post("/v1/admin/sessions/revoke-all", h.revokeAll)
			auth.Get("/v1/admin/accounts", h.searchAccounts)
			auth.Get("/v1/admin/accounts/{id}", h.accountDetail)
			auth.Post("/v1/admin/accounts/{id}/grants", h.createGrant)
			auth.Get("/v1/admin/grants", h.listGrants)
			auth.Post("/v1/admin/grants/{id}/revoke", h.revokeGrant)
			auth.Get("/v1/admin/audit", h.audit)
			auth.Get("/v1/admin/overview", h.overview)
			if h.Service.Team != nil {
				h.registerTeam(auth)
			}
			if h.Service.Factors != nil {
				h.registerSecondFactor(auth)
			}
		})
	})
}

func (h Handler) securityHeaders(next http.Handler) http.Handler {
	next = h.reportFailure(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (h Handler) fence(next http.Handler) http.Handler {
	if len(h.AllowedCIDRs) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := h.clientIP(r)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		addr = addr.Unmap()
		for _, prefix := range h.AllowedCIDRs {
			if prefix.Contains(addr) {
				next.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})
}

type sessionKey struct{}

func (h Handler) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName)
		if err != nil || cookie.Value == "" {
			writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
			return
		}
		session, err := h.Service.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			switch {
			case errors.Is(err, domain.ErrUnauthorized):
				writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
			case errors.Is(err, domain.ErrUnavailable):
				httpapi.NoteFailure(r.Context(), err)
				writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
			default:
				writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
			}
			return
		}
		if need := routeNeed(r); !session.Allows(need) {
			writeAdminError(w, r, http.StatusForbidden, "admin.forbidden")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session)))
	})
}

// routeNeed names the power of the matched route (B-BR-BO-01). Every admin
// surface passes here, so a route that nobody listed stays with the owner.
func routeNeed(r *http.Request) domain.Permission {
	route := chi.RouteContext(r.Context())
	if route == nil {
		return domain.OwnerOnly
	}
	need, _ := domain.RoutePermission(r.Method, route.RoutePattern())
	return need
}

func SessionFromContext(ctx context.Context) (app.Session, bool) {
	session, ok := ctx.Value(sessionKey{}).(app.Session)
	return session, ok
}

func (h Handler) login(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("key") {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	if !h.validOrigin(r) {
		writeAdminError(w, r, http.StatusForbidden, "admin.csrf")
		return
	}
	key, code, err := h.readLogin(r)
	if err != nil {
		writeBodyError(w, r, err)
		return
	}
	rawIP, err := h.clientIP(r)
	if err != nil {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	held := ""
	if cookie, err := r.Cookie(cookieName); err == nil {
		held = cookie.Value
	}
	result, err := h.Service.LoginWithCode(r.Context(), key, code, held, hashIP(rawIP), r.Header.Get("X-Request-ID"))
	if err != nil {
		if h.CodeAsked != nil && errors.Is(err, domain.ErrCodeRequired) {
			h.CodeAsked(r)
		}
		writeAdminServiceError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: result.Token, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
		Expires: result.ExpiresAt.UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"csrf_token": result.CSRFToken,
		"expires_at": result.ExpiresAt.UTC(),
	})
}

func (h Handler) whoami(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	held := session.Permissions
	if session.Owner() {
		held = domain.Permissions
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key_fingerprint": session.KeyFingerprint,
		"expires_at":      session.ExpiresAt.UTC(),
		"owner":           session.Owner(),
		"member_name":     session.MemberName,
		"permissions":     append([]domain.Permission{}, held...),
	})
}

func (h Handler) logout(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	h.mutate(w, r, session, "admin.logout", "admin_session", session.ID, func(m app.Mutation) (app.MutationResult, error) {
		return h.Service.Logout(r.Context(), session, m)
	})
}

func (h Handler) revokeAll(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	h.mutate(w, r, session, "admin.sessions.revoke-all", "admin_session", "", func(m app.Mutation) (app.MutationResult, error) {
		return h.Service.RevokeAll(r.Context(), session, m)
	})
}

// mutate is the single path for reason-only administrative mutations
// (ADM-06/ADM-10/ADM-12). Grant mutations reuse prepareMutation/finishMutation
// with their own validated body.
func (h Handler) mutate(w http.ResponseWriter, r *http.Request, session app.Session, action, targetType, targetID string, run func(app.Mutation) (app.MutationResult, error)) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := h.PrepareMutation(w, r, session, action, targetType, targetID, &dto)
	if !ok {
		return
	}
	reason := strings.TrimSpace(dto.Reason)
	if !domain.ValidReason(reason) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	m.Reason = reason
	result, err := run(m)
	h.FinishMutation(w, r, result, err, true)
}

// prepareMutation validates Origin, CSRF, the UUID idempotency key and the
// 16 KiB body before decoding the caller's DTO. It returns the mutation
// context with the body hash already bound to action and target.
func (h Handler) PrepareMutation(w http.ResponseWriter, r *http.Request, session app.Session, action, targetType, targetID string, dst any) (app.Mutation, bool) {
	if !h.validOrigin(r) {
		writeAdminError(w, r, http.StatusForbidden, "admin.csrf")
		return app.Mutation{}, false
	}
	presented := r.Header.Get(csrfHeader)
	if subtle.ConstantTimeCompare([]byte(domain.SaltedHash(session.CSRFSalt, presented)), []byte(session.CSRFHash)) != 1 {
		writeAdminError(w, r, http.StatusForbidden, "admin.csrf")
		return app.Mutation{}, false
	}
	key := r.Header.Get(idempotencyHeader)
	if !domain.ValidUUID(key) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return app.Mutation{}, false
	}
	raw, err := readAdminJSONRaw(r, dst)
	if err != nil {
		writeBodyError(w, r, err)
		return app.Mutation{}, false
	}
	rawIP, err := h.clientIP(r)
	if err != nil {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return app.Mutation{}, false
	}
	return app.Mutation{
		SessionID: session.ID, Need: routeNeed(r), Action: action, TargetType: targetType, TargetID: targetID,
		Key: key, RequestHash: requestHash(action, targetType, targetID, raw),
		RequestID: r.Header.Get("X-Request-ID"), ClientIPHash: hashIP(rawIP),
	}, true
}

func (h Handler) FinishMutation(w http.ResponseWriter, r *http.Request, result app.MutationResult, err error, clear bool) {
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	if clear {
		clearCookie(w)
	}
	if result.Status == http.StatusNoContent {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(result.Status)
	_, _ = w.Write(result.Body)
}

type accountView struct {
	Granted     bool      `json:"granted"`
	Paid        bool      `json:"paid"`
	AccountID   string    `json:"account_id"`
	Alias       string    `json:"alias"`
	DisplayName string    `json:"display_name,omitempty"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

type paidView struct {
	State      string     `json:"state"`
	ValidUntil *time.Time `json:"valid_until"`
}

func (h Handler) searchAccounts(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	for key, values := range query {
		if len(values) != 1 || (key != "q" && key != "status" && key != "access" && key != "cursor" && key != "limit") {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
	}
	limit, err := httpapi.ParseLimit(query.Get("limit"))
	if err != nil {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	filter := app.AccountFilter{Query: strings.TrimSpace(query.Get("q")), Status: query.Get("status"), Access: query.Get("access"), Limit: limit + 1}
	// Only the owner browses the whole directory. An employee looks one person up.
	if session, ok := SessionFromContext(r.Context()); !ok || (!session.Owner() && filter.Query == "") {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	hash := httpapi.FilterHash("admin-accounts-v1", filter.Query, filter.Status, filter.Access)
	if token := query.Get("cursor"); token != "" {
		if len(h.CursorSecret) < 32 {
			writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
			return
		}
		position, err := httpapi.Open(h.CursorSecret, token, hash, time.Now())
		stamp, id, ok := strings.Cut(position, ",")
		created, parseErr := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || !ok || parseErr != nil || !domain.ValidUUID(id) {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		filter.BeforeCreated, filter.BeforeID = created, id
	}
	items, err := h.Service.ListAccounts(r.Context(), filter)
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	next := ""
	if len(items) > limit {
		if len(h.CursorSecret) < 32 {
			writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
			return
		}
		items = items[:limit]
		last := items[limit-1]
		next = httpapi.Seal(h.CursorSecret, hash, last.CreatedAt.UTC().Format(time.RFC3339Nano)+","+last.ID, time.Now())
	}
	out := make([]accountView, 0, len(items))
	for _, item := range items {
		out = append(out, accountView{AccountID: item.ID, Alias: item.Alias, DisplayName: item.DisplayName, Status: item.Status, CreatedAt: item.CreatedAt, Granted: item.Granted, Paid: item.Paid})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

func (h Handler) accountDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := h.Service.AccountDetail(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	grants := make([]app.GrantView, 0, len(detail.Grants))
	for _, grant := range detail.Grants {
		grants = append(grants, app.View(grant))
	}
	writeJSON(w, http.StatusOK, struct {
		AccountID   string          `json:"account_id"`
		Alias       string          `json:"alias"`
		DisplayName string          `json:"display_name,omitempty"`
		Status      string          `json:"status"`
		CreatedAt   time.Time       `json:"created_at"`
		Grants      []app.GrantView `json:"grants"`
		Paid        paidView        `json:"paid"`
	}{detail.Account.ID, detail.Account.Alias, detail.Account.DisplayName, detail.Account.Status, detail.Account.CreatedAt, grants,
		paidView{State: detail.Paid.State, ValidUntil: detail.Paid.ValidUntil}})
}

type createGrantDTO struct {
	Tier      string          `json:"tier"`
	EndAt     json.RawMessage `json:"end_at"`
	Days      json.RawMessage `json:"days"`
	ReplaceID json.RawMessage `json:"replace_id"`
	Reason    string          `json:"reason"`
	Replace   bool            `json:"replace"`
}

func (h Handler) createGrant(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	accountID := chi.URLParam(r, "id")
	var dto createGrantDTO
	m, ok := h.PrepareMutation(w, r, session, "admin.grant.create", "entitlement_grant", accountID, &dto)
	if !ok {
		return
	}
	reason := strings.TrimSpace(dto.Reason)
	if !domain.ValidReason(reason) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	var days *int
	var endAt *time.Time
	var replaceID string
	if (dto.Days != nil && (dto.EndAt != nil || json.Unmarshal(dto.Days, &days) != nil || days == nil)) ||
		(dto.EndAt != nil && json.Unmarshal(dto.EndAt, &endAt) != nil) ||
		(dto.ReplaceID != nil && (json.Unmarshal(dto.ReplaceID, &replaceID) != nil || !domain.ValidUUID(replaceID) || !dto.Replace)) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	m.Reason = reason
	result, err := h.Service.CreateGrant(r.Context(), session, app.CreateGrantInput{
		AccountID: accountID, Tier: dto.Tier, EndAt: endAt, Days: days, Reason: reason, Replace: dto.Replace, ReplaceID: replaceID,
		Key: m.Key, RequestHash: m.RequestHash, RequestID: m.RequestID, ClientIPHash: m.ClientIPHash,
	})
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	body, err := json.Marshal(result)
	if err != nil {
		writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
		return
	}
	h.FinishMutation(w, r, app.MutationResult{Status: http.StatusCreated, Body: body, Replayed: result.Replayed}, nil, false)
}

type revokeGrantDTO struct {
	Reason string `json:"reason"`
}

func (h Handler) revokeGrant(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
		return
	}
	grantID := chi.URLParam(r, "id")
	var dto revokeGrantDTO
	m, ok := h.PrepareMutation(w, r, session, "admin.grant.revoke", "entitlement_grant", grantID, &dto)
	if !ok {
		return
	}
	reason := strings.TrimSpace(dto.Reason)
	if !domain.ValidReason(reason) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	m.Reason = reason
	view, replayed, err := h.Service.RevokeGrant(r.Context(), session, app.RevokeGrantInput{
		GrantID: grantID, Reason: reason, Key: m.Key, RequestHash: m.RequestHash,
		RequestID: m.RequestID, ClientIPHash: m.ClientIPHash,
	})
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	body, err := json.Marshal(view)
	if err != nil {
		writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
		return
	}
	h.FinishMutation(w, r, app.MutationResult{Status: http.StatusOK, Body: body, Replayed: replayed}, nil, false)
}

func (h Handler) audit(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	targetID := strings.TrimSpace(r.URL.Query().Get("target_id"))
	limit, err := httpapi.ParseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	member := strings.TrimSpace(r.URL.Query().Get("member"))
	if member != "" && member != app.AuditByOwner && !domain.ValidUUID(member) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	filters := []string{"admin-audit-v1", action + "|" + targetID}
	// Only when given, so the cursors issued before the filter existed open.
	if member != "" {
		filters = append(filters, member)
	}
	hash := httpapi.FilterHash(filters...)
	filter := app.AuditFilter{Action: action, TargetID: targetID, Member: member, Limit: limit + 1}
	cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
	if cursor != "" {
		if len(h.CursorSecret) < 32 {
			writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
			return
		}
		position, err := httpapi.Open(h.CursorSecret, cursor, hash, time.Now())
		if err != nil {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		stamp, id, ok := strings.Cut(position, ",")
		if !ok {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		beforeAt, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		beforeID, err := strconv.ParseInt(id, 10, 64)
		if err != nil || beforeID <= 0 {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		filter.BeforeAt, filter.BeforeID = beforeAt, beforeID
	}
	events, err := h.Service.AdminListAudit(r.Context(), filter)
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	next := ""
	if len(events) > limit {
		events = events[:limit]
		last := events[len(events)-1]
		next = httpapi.Seal(h.CursorSecret, hash, last.At.UTC().Format(time.RFC3339Nano)+","+strconv.FormatInt(last.ID, 10), time.Now())
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": events, "next_cursor": next})
}

func (h Handler) listGrants(w http.ResponseWriter, r *http.Request) {
	tierRaw := strings.TrimSpace(r.URL.Query().Get("tier"))
	stateRaw := strings.TrimSpace(r.URL.Query().Get("state"))
	if tierRaw != "" && !entdomain.ValidTier(entdomain.Tier(tierRaw)) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	if stateRaw != "" && stateRaw != string(entdomain.StateActive) && stateRaw != string(entdomain.StateRevoked) {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	limit, err := httpapi.ParseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
		return
	}
	filter := entdomain.GrantFilter{Tier: entdomain.Tier(tierRaw), State: entdomain.State(stateRaw), Limit: limit + 1}
	cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
	if cursor != "" {
		if len(h.CursorSecret) < 32 {
			writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
			return
		}
		position, err := httpapi.Open(h.CursorSecret, cursor, httpapi.FilterHash("admin-grants-v1", tierRaw+"|"+stateRaw), time.Now())
		if err != nil {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		stamp, id, ok := strings.Cut(position, ",")
		if !ok || !domain.ValidUUID(id) {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		created, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
			return
		}
		filter.BeforeCreated, filter.BeforeID = created, id
	}
	grants, err := h.Service.ListGrants(r.Context(), filter)
	if err != nil {
		writeAdminServiceError(w, r, err)
		return
	}
	next := ""
	if len(grants) > limit {
		grants = grants[:limit]
		last := grants[len(grants)-1]
		next = httpapi.Seal(h.CursorSecret, httpapi.FilterHash("admin-grants-v1", tierRaw+"|"+stateRaw), last.CreatedAt.UTC().Format(time.RFC3339Nano)+","+last.ID, time.Now())
	}
	items := make([]app.GrantView, 0, len(grants))
	for _, grant := range grants {
		items = append(items, app.View(grant))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (h Handler) validOrigin(r *http.Request) bool {
	return h.Origin != "" && r.Header.Get("Origin") == h.Origin
}

func (h Handler) clientIP(r *http.Request) (string, error) {
	if h.ClientIP == nil {
		return "", errors.New("admin: client resolver unavailable")
	}
	return h.ClientIP(r)
}

func readAdminJSON(r *http.Request, dst any) error {
	_, err := readAdminJSONRaw(r, dst)
	return err
}

func readAdminJSONRaw(r *http.Request, dst any) ([]byte, error) {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		return nil, domain.ErrInvalid
	}
	raw, err := httpapi.ReadBody(r, maxBodyBytes)
	if err != nil {
		return nil, err
	}
	if err := httpapi.DecodeJSON(raw, dst); err != nil {
		return nil, domain.ErrInvalid
	}
	return raw, nil
}

func writeBodyError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, httpapi.ErrBodyTooLarge) {
		writeAdminError(w, r, http.StatusRequestEntityTooLarge, "admin.too-large")
		return
	}
	writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
}

func writeAdminServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var limited *domain.RateLimitedError
	switch {
	case errors.As(err, &limited):
		w.Header().Set("Retry-After", strconv.FormatInt(int64(math.Ceil(limited.RetryAfter.Seconds())), 10))
		writeAdminError(w, r, http.StatusTooManyRequests, "admin.rate-limited")
	case errors.Is(err, domain.ErrDenied), errors.Is(err, domain.ErrUnauthorized):
		writeAdminError(w, r, http.StatusUnauthorized, "admin.denied")
	// Never 401: the panel reads that as a lost session.
	case errors.Is(err, domain.ErrSignInAge):
		writeAdminError(w, r, http.StatusForbidden, "admin.sign-in-required")
	case errors.Is(err, domain.ErrCodeRefused):
		writeAdminError(w, r, http.StatusForbidden, "admin.code-refused")
	case errors.Is(err, domain.ErrKeyRefused):
		writeAdminError(w, r, http.StatusForbidden, "admin.key-refused")
	case errors.Is(err, domain.ErrCodeRequired):
		writeAdminError(w, r, http.StatusForbidden, "admin.code-required")
	case errors.Is(err, domain.ErrForbidden):
		writeAdminError(w, r, http.StatusForbidden, "admin.forbidden")
	case errors.Is(err, domain.ErrNameTaken):
		writeAdminError(w, r, http.StatusConflict, "team.name-taken")
	case errors.Is(err, domain.ErrStale):
		writeAdminError(w, r, http.StatusConflict, "team.stale")
	case errors.Is(err, domain.ErrState):
		writeAdminError(w, r, http.StatusConflict, "team.state")
	case errors.Is(err, domain.ErrLimit):
		writeAdminError(w, r, http.StatusConflict, "team.limit")
	case errors.Is(err, domain.ErrCSRF):
		writeAdminError(w, r, http.StatusForbidden, "admin.csrf")
	case errors.Is(err, domain.ErrInvalid):
		writeAdminError(w, r, http.StatusBadRequest, "admin.invalid")
	case errors.Is(err, domain.ErrConflict):
		writeAdminError(w, r, http.StatusConflict, "admin.conflict")
	case errors.Is(err, entdomain.ErrIneligible):
		writeAdminError(w, r, http.StatusConflict, "entitlement.account-ineligible")
	case errors.Is(err, entdomain.ErrExists):
		writeAdminError(w, r, http.StatusConflict, "entitlement.exists")
	case errors.Is(err, entdomain.ErrAlreadyRevoked):
		writeAdminError(w, r, http.StatusConflict, "entitlement.already-revoked")
	case errors.Is(err, entdomain.ErrNotFound), errors.Is(err, domain.ErrNotFound):
		writeAdminError(w, r, http.StatusNotFound, "admin.not-found")
	case errors.Is(err, entdomain.ErrInvalid):
		writeAdminError(w, r, http.StatusBadRequest, "entitlement.invalid")
	case errors.Is(err, entdomain.ErrUnavailable):
		httpapi.NoteFailure(r.Context(), err)
		writeAdminError(w, r, http.StatusServiceUnavailable, "entitlement.unavailable")
	default:
		httpapi.NoteFailure(r.Context(), err)
		writeAdminError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
	}
}

func writeAdminError(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
	httpapi.WriteError(w, r, status, code, "admin request refused", nil)
}

// WriteError and WriteJSON give other admin surfaces the same answers.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code string) {
	writeAdminError(w, r, status, code)
}

func WriteJSON(w http.ResponseWriter, status int, value any) { writeJSON(w, status, value) }

func writeJSON(w http.ResponseWriter, status int, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0).UTC(),
	})
}

// hashIP digests the client that the login limits and the audit know: an IPv4
// address, or the /64 network that one IPv6 line owns.
func hashIP(raw string) string {
	if addr, err := netip.ParseAddr(raw); err == nil {
		client := identity.ClientNetwork(addr, identity.ClientIPv6Bits)
		raw = client.String()
		if client.Addr().Is4() {
			raw = client.Addr().String()
		}
	}
	sum := sha256.Sum256([]byte("admin-client-ip\x00" + raw))
	return hex.EncodeToString(sum[:])
}

func requestHash(action, targetType, targetID string, body []byte) string {
	sum := sha256.Sum256([]byte(action + "\x00" + targetType + "\x00" + targetID + "\x00" + string(body)))
	return hex.EncodeToString(sum[:])
}

// AdminMiddleware exposes the same security headers, CIDR fence and session
// check to later admin surfaces (contributors, roles) mounted from other
// modules.
func (h Handler) AdminMiddleware() []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{h.securityHeaders, h.fence, h.RequireSession}
}
