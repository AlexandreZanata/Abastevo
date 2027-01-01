// Package http exposes the FREE account contract through real request
// binding (P13-T02C, P13-T03C). Every account response is no-store; error
// envelopes carry stable machine codes and static messages, never
// addresses, codes, tokens or provider subjects. Code issuance answers
// 202 identically for unknown addresses, cooldown hits and quota
// exhaustion, so no oracle leaks registration. Only the per-client
// allowance, which never looks at the address, answers 429 before
// that. Provider link/unlink
// derive the caller account server-side from a live session; client
// account identifiers are never trusted.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// SEC01-D retry hints (stable, documented): aggregate admission frees
// as the hourly window slides (upper bound 3600s); session budget
// frees on revoke/expiry or user action (polite 60s hint, not a slot
// guarantee). Headers never carry identity.
const (
	retryAfterAggregateSeconds = "3600"
	retryAfterBudgetSeconds    = "60"
)

// Service is the account use-case port behind the handlers.
type Service interface {
	RequestCodeWithPurpose(ctx context.Context, address string, purpose domain.CodePurpose, locale string) error
	CreateKeyAccount(ctx context.Context, username string) (application.KeyAccount, error)
	LoginWithKeyPurpose(ctx context.Context, rawKey string, purpose domain.SessionPurpose) (application.AuthResult, error)
	Refresh(ctx context.Context, familyID, refreshToken string) (application.Session, error)
	ValidateAccess(ctx context.Context, familyID, accessToken string) (string, error)
	RevokeAll(ctx context.Context, accountID string) error
	LinkProvider(ctx context.Context, familyID, accessToken, provider, rawToken, audience, nonce string) (domain.ProviderLink, error)
	LoginWithProvider(ctx context.Context, req application.ProviderLogin) (application.AuthResult, error)
	LoginWithCompanyGoogle(ctx context.Context, req application.ProviderLogin) (application.AuthResult, error)
	LinkGoogleNative(ctx context.Context, familyID, accessToken string, req application.ProviderLogin) (domain.ProviderLink, error)
	UnlinkProvider(ctx context.Context, accountID, provider string) error
	ListProviders(ctx context.Context, accountID string) ([]domain.ProviderLink, error)
	DeleteAccount(ctx context.Context, accountID string) (application.DeletionReceipt, error)
	BindContributor(ctx context.Context, familyID, accessToken, contributorID, proof string) (domain.ContributorBinding, error)
	UnbindContributor(ctx context.Context, familyID, accessToken, contributorID string) error
	ListBindings(ctx context.Context, familyID, accessToken string) ([]domain.ContributorBinding, error)

	SignUp(ctx context.Context, name, email, code string) (application.VerifiedKeyResult, error)
	RecoverKey(ctx context.Context, email, code string) (application.VerifiedKeyResult, error)
	Profile(ctx context.Context, familyID, accessToken string) (domain.AccountProfile, error)
	UpdateName(ctx context.Context, familyID, accessToken, name string) (domain.AccountProfile, error)
	SetRecoveryEmail(ctx context.Context, familyID, accessToken, email, code string) (domain.AccountProfile, error)
}

// Handler serves the account routes with an injected service.
// Audience is the frozen server-side OIDC audience ("anpfuel-backend");
// client audience flags are untrusted and never read.
type Handler struct {
	Created  func(*http.Request)
	Service  Service
	Audience string
	// CreationBudget is spent by every account-creating request (legacy
	// username and email sign-up) and CodeBudget by every email code
	// request, before the shared aggregate budgets are consulted.
	// RecoveryBudget is spent by every key recovery, before its code is
	// checked.
	CreationBudget ClientBudget
	CodeBudget     ClientBudget
	RecoveryBudget ClientBudget
	PreviewExit    func(ctx context.Context, accountID string, limit int, afterOrgID string) ([]kernel.ExitOrganization, string, error)
}

// RegisterRoutes mounts the additive account paths.
func (h Handler) RegisterRoutes(r chi.Router) {
	r.Post("/v1/accounts/email/codes", h.requestCode)
	r.Post("/v1/accounts/email/consume", emailLoginRetired)
	r.Post("/v1/accounts/keys/signup", h.signUp)
	r.Post("/v1/accounts/recovery", h.recoverKey)
	r.Post("/v1/accounts/profile", h.profile)
	r.Post("/v1/accounts/profile/name", h.updateName)
	r.Post("/v1/accounts/recovery-email", h.setRecoveryEmail)
	r.Post("/v1/accounts/keys", h.createKeyAccount)
	r.Post("/v1/accounts/keys/login", h.loginWithKey)
	r.Post("/v1/accounts/sessions/refresh", h.refresh)
	r.Post("/v1/accounts/sessions/revoke", h.revoke)
	r.Post("/v1/accounts/providers/login", h.loginWithProvider)
	r.Post("/v1/accounts/providers/link", h.linkProvider)
	r.Post("/v1/accounts/providers/link-native", h.linkGoogleNative)
	r.Post("/v1/accounts/providers/unlink", h.unlinkProvider)
	r.Post("/v1/accounts/providers/list", h.listProviders)
	r.Post("/v1/accounts/deletion/preview", h.previewDeletion)
	r.Post("/v1/accounts/deletion", h.deleteAccount)
	r.Post("/v1/accounts/bindings/bind", h.bindContributor)
	r.Post("/v1/accounts/bindings/unbind", h.unbindContributor)
	r.Post("/v1/accounts/bindings/list", h.listBindings)
}

func (h Handler) audience() string {
	if h.Audience != "" {
		return h.Audience
	}
	return "anpfuel-backend"
}

func read(r *http.Request, dst any) error {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		return errors.New("JSON required")
	}
	raw, err := httpapi.ReadBody(r, 8<<10)
	if err != nil {
		return err
	}
	return httpapi.DecodeJSON(raw, dst)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := http.StatusUnauthorized, "account.code-unknown", "valid account proof required"
	retryAfter := ""
	switch domain.VerdictCode(err) {
	case "code-consumed":
		status, code, msg = http.StatusUnauthorized, "account.code-consumed", "code already used"
	case "code-expired":
		status, code, msg = http.StatusUnauthorized, "account.code-expired", "code expired"
	case "code-attempts-exhausted":
		status, code, msg = http.StatusUnauthorized, "account.code-attempts-exhausted", "code locked"
	case "admission-exhausted":
		status, code, msg = http.StatusTooManyRequests, "account.admission-exhausted", "admission budget exhausted, retry later"
		retryAfter = retryAfterAggregateSeconds
	case "session-budget-exhausted":
		status, code, msg = http.StatusTooManyRequests, "account.session-budget-exhausted", "session budget exhausted, manage sessions and retry"
		retryAfter = retryAfterBudgetSeconds
	case "session-reuse-revoked":
		status, code, msg = http.StatusUnauthorized, "account.session-reuse-revoked", "session revoked"
	case "session-invalid":
		status, code, msg = http.StatusUnauthorized, "account.session-invalid", "valid account proof required"
	case "session-revoked":
		status, code, msg = http.StatusUnauthorized, "account.session-revoked", "session revoked"
	case "session-expired":
		status, code, msg = http.StatusUnauthorized, "account.session-expired", "session expired"
	case "oidc-unknown-issuer":
		status, code, msg = http.StatusUnauthorized, "account.oidc-unknown-issuer", "provider proof rejected"
	case "oidc-wrong-audience":
		status, code, msg = http.StatusUnauthorized, "account.oidc-wrong-audience", "provider proof rejected"
	case "oidc-expired":
		status, code, msg = http.StatusUnauthorized, "account.oidc-expired", "provider proof expired"
	case "oidc-nonce-reused":
		status, code, msg = http.StatusUnauthorized, "account.oidc-nonce-reused", "provider proof already used"
	case "oidc-nonce-mismatch":
		status, code, msg = http.StatusUnauthorized, "account.oidc-nonce-mismatch", "provider proof rejected"
	case "oidc-unavailable":
		status, code, msg = http.StatusServiceUnavailable, "account.oidc-unavailable", "provider temporarily unavailable"
	case "link-cross-account-refused":
		status, code, msg = http.StatusForbidden, "account.link-cross-account-refused", "provider proof belongs to another account"
	case "link-email-only-refused":
		status, code, msg = http.StatusForbidden, "account.link-email-only-refused", "email match is not linking proof"
	case "link-last-method-refused":
		status, code, msg = http.StatusConflict, "account.link-last-method-refused", "last login method cannot be removed"
	case "link-provider-not-linked":
		status, code, msg = http.StatusNotFound, "account.link-provider-not-linked", "provider not linked"
	case "account-unknown":
		status, code, msg = http.StatusUnauthorized, "account.account-unknown", "valid account proof required"
	case "account-suspended":
		status, code, msg = http.StatusForbidden, "account.account-suspended", "account suspended"
	case "account-deleted":
		status, code, msg = http.StatusGone, "account.account-deleted", "account deleted"
	case "enterprise-last-owner":
		status, code, msg = http.StatusConflict, "LAST_OWNER", "transfer organization ownership before deleting the account"
	case "enterprise-policy-unavailable":
		status, code, msg = http.StatusServiceUnavailable, "account.enterprise-policy-unavailable", "organization access review temporarily unavailable"
	case "binding-cross-account-refused":
		status, code, msg = http.StatusForbidden, "account.binding-cross-account-refused", "contributor bound to another account"
	case "binding-not-found":
		status, code, msg = http.StatusNotFound, "account.binding-not-found", "contributor binding not found"
	case "binding-invalid":
		status, code, msg = http.StatusBadRequest, "account.binding-invalid", "malformed binding request"
	case "key-unavailable":
		status, code, msg = http.StatusServiceUnavailable, "account.key-unavailable", "key verifier unavailable"
	case "key-proof-denied":
		status, code, msg = http.StatusUnauthorized, "account.key-proof-denied", "key proof denied"
	case "address-linked":
		status, code, msg = http.StatusConflict, "account.address-linked", "verified address already belongs to an account"
	case "name-invalid":
		status, code, msg = http.StatusBadRequest, "account.name-invalid", "invalid public name"
	case "email-invalid":
		status, code, msg = http.StatusBadRequest, "account.email-invalid", "invalid email"
	case "recovery-no-account":
		status, code, msg = http.StatusNotFound, "account.recovery-no-account", "no account for the verified recovery address"
	case "reauthentication-required":
		status, code, msg = http.StatusForbidden, "account.reauthentication-required", "sign in again before changing recovery access"
	case "email-login-retired":
		status, code, msg = http.StatusGone, "account.email-login-retired", "sign in with Google or an account key"
	case "username-taken":
		status, code, msg = http.StatusConflict, "account.username-taken", "username already taken"
	case "username-invalid":
		status, code, msg = http.StatusBadRequest, "account.username-invalid", "invalid username"
	case "key-invalid":
		status, code, msg = http.StatusUnauthorized, "account.key-invalid", "valid account key required"
	case "key-collision", "address-busy":
		status, code, msg = http.StatusServiceUnavailable, "account.unavailable", "account service unavailable"
	case "erasure-wiring-missing", "billing-exit-wiring-missing":
		status, code, msg = http.StatusServiceUnavailable, "account.unavailable", "account service unavailable"
	case "provider-email-in-use":
		status, code, msg = http.StatusConflict, "account.provider-email-in-use", "recovery email already in use"
	case "mail-delivery-unavailable":
		status, code, msg = http.StatusServiceUnavailable, "account.unavailable", "account service unavailable"
	case "provider-unavailable":
		status, code, msg = http.StatusServiceUnavailable, "account.provider-unavailable", "provider sign-in unavailable"
	case "provider-proof-malformed", "session-purpose-invalid":
		status, code, msg = http.StatusBadRequest, "account.bad-body", "malformed account request"
	case "ok", "invalid-value":
		// A failure no rule names is ours, not the caller's: answering 401 here
		// made clients drop a valid session and its saved key.
		status, code, msg = http.StatusServiceUnavailable, "account.unavailable", "account service unavailable"
	}
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	httpapi.WriteError(w, r, status, code, msg, nil)
}

func bad(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, r, 400, "account.bad-body", "malformed account request", nil)
}

func write(w http.ResponseWriter, r *http.Request, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		httpapi.WriteError(w, r, 500, "account.unavailable", "account service unavailable", nil)
		return
	}
	httpapi.WriteJSON(w, r, status, "no-store", raw)
}

func validEmail(address string) bool {
	return domain.ValidEmail(address)
}

func (h Handler) requestCode(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Email   string             `json:"email"`
		Purpose domain.CodePurpose `json:"purpose"`
		Locale  string             `json:"locale"`
	}
	if err := read(r, &dto); err != nil || !validEmail(dto.Email) || !dto.Purpose.Valid() {
		bad(w, r)
		return
	}
	if !spend(w, r, h.CodeBudget) {
		return
	}
	// All admitted well-formed requests have one public response. The service
	// compensates and observes redacted delivery failures internally.
	_ = h.Service.RequestCodeWithPurpose(r.Context(), dto.Email, dto.Purpose, dto.Locale)
	write(w, r, http.StatusAccepted, map[string]string{"status": "sent"})
}

type accountJSON struct {
	AccountID  string `json:"account_id"`
	Alias      string `json:"public_alias"`
	Status     string `json:"status"`
	PublicName string `json:"public_name,omitempty"`
}

type sessionJSON struct {
	FamilyID        string `json:"family_id"`
	AccountID       string `json:"account_id"`
	AccessToken     string `json:"access_token"`
	RefreshToken    string `json:"refresh_token"`
	AccessExpires   string `json:"access_expires_at"`
	AbsoluteExpires string `json:"absolute_expires_at"`
}

func sessionJSONOf(s application.Session) sessionJSON {
	return sessionJSON{
		FamilyID:        s.FamilyID,
		AccountID:       s.AccountID,
		AccessToken:     s.AccessToken,
		RefreshToken:    s.RefreshToken,
		AccessExpires:   time.Unix(s.AccessExpires, 0).UTC().Format(time.RFC3339),
		AbsoluteExpires: time.Unix(s.AbsoluteExpires, 0).UTC().Format(time.RFC3339),
	}
}

// createKeyAccount mints an anonymous account for a username and returns
// the account key exactly once. The key never persists server-side beyond
// its salted verifier; the response is no-store like every account reply.
func (h Handler) createKeyAccount(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Username string `json:"username"`
	}
	if err := read(r, &dto); err != nil || !domain.ValidUsername(dto.Username) {
		bad(w, r)
		return
	}
	if !spend(w, r, h.CreationBudget) {
		return
	}
	got, err := h.Service.CreateKeyAccount(r.Context(), dto.Username)
	if err != nil {
		fail(w, r, err)
		return
	}
	if h.Created != nil {
		h.Created(r)
	}
	write(w, r, http.StatusCreated, map[string]any{
		"username":    got.Account.Alias,
		"account_key": got.Key,
	})
}

// loginWithKey opens a session for the account key alone. Unknown, wrong
// and malformed keys share one 401 with no oracle. An absent (or null)
// purpose is "standard", the rotating app session; "company_web" asks for
// the company web app's single-use, non-refreshable family. Any other
// purpose is a malformed request.
func (h Handler) loginWithKey(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		AccountKey string  `json:"account_key"`
		Purpose    *string `json:"purpose"`
	}
	if err := read(r, &dto); err != nil || dto.AccountKey == "" {
		bad(w, r)
		return
	}
	purpose := domain.SessionPurposeStandard
	if dto.Purpose != nil {
		parsed, ok := domain.ParseSessionPurpose(*dto.Purpose)
		if !ok {
			bad(w, r)
			return
		}
		purpose = parsed
	}
	got, err := h.Service.LoginWithKeyPurpose(r.Context(), dto.AccountKey, purpose)
	if err != nil {
		fail(w, r, err)
		return
	}
	if got.Created && h.Created != nil {
		h.Created(r)
	}
	write(w, r, http.StatusOK, map[string]any{
		"account":          accountJSON{AccountID: got.Account.ID, Alias: got.Account.Alias, Status: got.Account.Status, PublicName: got.Account.PublicName()},
		"session":          sessionJSONOf(got.Session),
		"created":          got.Created,
		"profile_complete": got.Account.DisplayName != "",
	})
}

func (h Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID     string `json:"family_id"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.RefreshToken == "" {
		bad(w, r)
		return
	}
	sess, err := h.Service.Refresh(r.Context(), dto.FamilyID, dto.RefreshToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"session": sessionJSONOf(sess)})
}

func (h Handler) revoke(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" {
		bad(w, r)
		return
	}
	accountID, err := h.Service.ValidateAccess(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.RevokeAll(r.Context(), accountID); err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]string{"status": "revoked"})
}

type providerLinkJSON struct {
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
	LinkedAt string `json:"linked_at"`
}

func providerLinkJSONOf(l domain.ProviderLink) providerLinkJSON {
	return providerLinkJSON{
		Provider: l.Provider,
		Subject:  l.Subject,
		LinkedAt: time.Unix(l.LinkedAt, 0).UTC().Format(time.RFC3339),
	}
}

func validProvider(provider string) bool {
	return provider == "google" || provider == "apple"
}

// linkProvider binds a verified provider subject to the session-owned
// account. The account derives server-side from a recent sign-in; client
// account identifiers are never trusted and the expected audience stays
// server-side.
func (h Handler) linkProvider(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
		Provider    string `json:"provider"`
		IDToken     string `json:"id_token"`
		Nonce       string `json:"nonce"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" ||
		!validProvider(dto.Provider) || dto.IDToken == "" || dto.Nonce == "" {
		bad(w, r)
		return
	}
	link, err := h.Service.LinkProvider(r.Context(), dto.FamilyID, dto.AccessToken, dto.Provider, dto.IDToken, h.audience(), dto.Nonce)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"provider_link": providerLinkJSONOf(link)})
}

// loginWithProvider exchanges a verified native identity token for a free
// account session. Only Apple consumes optional authorization codes.
func (h Handler) loginWithProvider(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Purpose           *string `json:"purpose"`
		Provider          string  `json:"provider"`
		IDToken           string  `json:"id_token"`
		Nonce             string  `json:"nonce"`
		AuthorizationCode string  `json:"authorization_code"`
	}
	if err := read(r, &dto); err != nil || !validProvider(dto.Provider) || dto.IDToken == "" || dto.Nonce == "" {
		bad(w, r)
		return
	}
	login := h.Service.LoginWithProvider
	if dto.Purpose != nil {
		if *dto.Purpose != "company_web" || dto.Provider != "google" || dto.AuthorizationCode != "" {
			bad(w, r)
			return
		}
		login = h.Service.LoginWithCompanyGoogle
	}
	got, err := login(r.Context(), application.ProviderLogin{
		Provider:          dto.Provider,
		IDToken:           dto.IDToken,
		Nonce:             dto.Nonce,
		AuthorizationCode: dto.AuthorizationCode,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	account := accountJSON{AccountID: got.Account.ID, Alias: got.Account.Alias, Status: got.Account.Status}
	if got.Created && h.Created != nil {
		h.Created(r)
	}
	response := map[string]any{"session": sessionJSONOf(got.Session), "created": got.Created}
	if dto.Provider == "google" {
		account.PublicName = got.Account.PublicName()
		response["profile_complete"] = got.Account.DisplayName != ""
	}
	response["account"] = account
	write(w, r, http.StatusOK, response)
}

// unlinkProvider removes one provider binding from the session-owned
// account, refusing the last login method.
func (h Handler) unlinkProvider(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
		Provider    string `json:"provider"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" ||
		!validProvider(dto.Provider) {
		bad(w, r)
		return
	}
	accountID, err := h.Service.ValidateAccess(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.UnlinkProvider(r.Context(), accountID, dto.Provider); err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]string{"status": "unlinked"})
}

// bindContributor links one device contributor to the session-owned
// account (P13-T04C). Both proofs travel in the JSON body: the live
// account session and the contributor key proof over the ceremony
// statement. The account derives server-side; caller-supplied account
// IDs are never trusted.
func (h Handler) bindContributor(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID      string `json:"family_id"`
		AccessToken   string `json:"access_token"`
		ContributorID string `json:"contributor_id"`
		Proof         string `json:"proof"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" ||
		strings.TrimSpace(dto.ContributorID) == "" || strings.TrimSpace(dto.Proof) == "" {
		bad(w, r)
		return
	}
	binding, err := h.Service.BindContributor(r.Context(), dto.FamilyID, dto.AccessToken, dto.ContributorID, dto.Proof)
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{"binding": bindingJSONOf(binding)})
}

// unbindContributor removes one contributor binding from the
// session-owned account.
func (h Handler) unbindContributor(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID      string `json:"family_id"`
		AccessToken   string `json:"access_token"`
		ContributorID string `json:"contributor_id"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" ||
		strings.TrimSpace(dto.ContributorID) == "" {
		bad(w, r)
		return
	}
	if err := h.Service.UnbindContributor(r.Context(), dto.FamilyID, dto.AccessToken, dto.ContributorID); err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]string{"status": "unbound"})
}

// listBindings returns the contributor bindings of the session-owned
// account. Proofs and fingerprints in the response are public binding
// identifiers, never secrets.
func (h Handler) listBindings(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" {
		bad(w, r)
		return
	}
	bindings, err := h.Service.ListBindings(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := make([]bindingJSON, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, bindingJSONOf(b))
	}
	write(w, r, http.StatusOK, map[string]any{"bindings": out})
}

type bindingJSON struct {
	ContributorID  string `json:"contributor_id"`
	KeyFingerprint string `json:"key_fingerprint"`
	BoundAt        string `json:"bound_at"`
}

func bindingJSONOf(b domain.ContributorBinding) bindingJSON {
	return bindingJSON{
		ContributorID:  b.ContributorID,
		KeyFingerprint: b.KeyFingerprint,
		BoundAt:        time.Unix(b.BoundAt, 0).UTC().Format(time.RFC3339),
	}
}

// previewDeletion lists the caller's active and suspended organizations and
// what each retains before account deletion confirmation (BR-IDN-043). It is
// advisory only; deletion still enforces locking ownership checks.
func (h Handler) previewDeletion(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
		AfterOrgID  string `json:"after_org_id"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" {
		bad(w, r)
		return
	}
	if dto.AfterOrgID != "" {
		if id, err := kernel.ParseOrgID(dto.AfterOrgID); err != nil || id.String() != dto.AfterOrgID {
			bad(w, r)
			return
		}
	}
	accountID, err := h.Service.ValidateAccess(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	if h.PreviewExit == nil {
		fail(w, r, domain.ErrEnterprisePolicyUnavailable)
		return
	}
	orgs, nextAfter, err := h.PreviewExit(r.Context(), accountID, 50, dto.AfterOrgID)
	if err != nil {
		fail(w, r, domain.ErrEnterprisePolicyUnavailable)
		return
	}
	recheckID, err := h.Service.ValidateAccess(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil || recheckID != accountID {
		if err != nil {
			fail(w, r, err)
		} else {
			fail(w, r, domain.ErrSessionInvalid)
		}
		return
	}
	type previewOrgJSON struct {
		OrganizationID string   `json:"organization_id"`
		Name           string   `json:"name"`
		LastOwner      bool     `json:"last_owner"`
		Retains        []string `json:"retains"`
	}
	items := make([]previewOrgJSON, 0, len(orgs))
	for _, o := range orgs {
		items = append(items, previewOrgJSON{
			OrganizationID: o.ID,
			Name:           o.Name,
			LastOwner:      o.LastOwner,
			Retains:        []string{"EMPLOYEE_RECORD", "BUSINESS_RECORDS"},
		})
	}
	write(w, r, http.StatusOK, map[string]any{
		"organizations":     items,
		"next_after_org_id": nextAfter,
	})
}

// deleteAccount erases the session-owned account (P13-T04A rights
// deletion + SEC04-B linkage): status flips to deleted, every session
// family is revoked, bindings drop with durable erasure intents, and
// owned scope cleanup is enqueued. The response is a receipt of the
// recorded intent (SEC04-A) — acknowledgement, never completion.
func (h Handler) deleteAccount(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" {
		bad(w, r)
		return
	}
	accountID, err := h.Service.ValidateAccess(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	receipt, err := h.Service.DeleteAccount(r.Context(), accountID)
	if errors.Is(err, domain.ErrRevendasRenewal) {
		httpapi.WriteError(w, r, http.StatusConflict, "account.revendas_renewal", "Cancel the Revendas renewal at /revendas/#account before deleting the account.", nil)
		return
	}
	if errors.Is(err, domain.ErrMarketRenewal) {
		httpapi.WriteError(w, r, http.StatusConflict, "account.market_renewal", "Wait for Checkout to expire or cancel Mercado Pro renewal at /mercado/pro/ before deleting the account.", nil)
		return
	}
	if errors.Is(err, domain.ErrPautaRenewal) {
		httpapi.WriteError(w, r, http.StatusConflict, "account.pauta_renewal", "Cancel the Pauta renewal at /pauta/ before deleting the account.", nil)
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	write(w, r, http.StatusOK, map[string]any{
		"status": "deleted", "erasure_requested": receipt.ErasureRequested,
	})
}

// listProviders returns the provider bindings of the session-owned
// account. Session proof travels in the JSON body (never the URL) and
// the response carries opaque subjects only.
func (h Handler) listProviders(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
	}
	if err := read(r, &dto); err != nil || dto.FamilyID == "" || dto.AccessToken == "" {
		bad(w, r)
		return
	}
	accountID, err := h.Service.ValidateAccess(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		fail(w, r, err)
		return
	}
	links, err := h.Service.ListProviders(r.Context(), accountID)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := make([]providerLinkJSON, 0, len(links))
	for _, l := range links {
		out = append(out, providerLinkJSONOf(l))
	}
	write(w, r, http.StatusOK, map[string]any{"providers": out})
}
