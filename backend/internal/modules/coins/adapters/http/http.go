// Package http serves the owner routes of Abastevo Coins
// (docs/product/community/coins.md). Each is a POST with the account session
// in the body and no-store; the commands also need the device signature. The
// session, the binding and the key are checked again inside the transaction of
// the command.
package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// Service is the use-case port; application.Service implements it.
type Service interface {
	Wallet(ctx context.Context, p app.Principal) (app.Wallet, error)
	Ledger(ctx context.Context, p app.Principal, before int64, limit int) ([]app.LedgerEntry, error)
	Join(ctx context.Context, p app.Principal, installationID, termsVersion string) (app.Membership, error)
	Leave(ctx context.Context, p app.Principal) (app.Membership, error)
	SetGuardian(ctx context.Context, p app.Principal, show bool) (app.Membership, error)
	Redeem(ctx context.Context, p app.Principal, operationID, offerID string) (app.Redemption, error)
}

// QuotaError refuses a command until the window of the account ends.
type QuotaError struct{ RetryAfter time.Duration }

func (*QuotaError) Error() string { return "coins: too many commands" }

// Handler mounts the owner routes. A missing dependency answers 503.
type Handler struct {
	Service Service
	// Sessions resolves (family_id, access_token) to the live account.
	Sessions func(ctx context.Context, familyID, accessToken string) (string, error)
	// SignedOwner verifies the request proof and that its key is bound to
	// the account, and returns the contributor and the key.
	SignedOwner func(r *http.Request, accountID string) (string, string, error)
	// Quota consumes one command of the account or returns a *QuotaError. It
	// runs after both proofs, so nobody else can use up the account's quota.
	Quota func(ctx context.Context, accountID string) error
}

const (
	maxBody       = 8 << 10
	defaultLedger = 20
	maxLedger     = 100
)

// RegisterRoutes mounts the API on r.
func (h Handler) RegisterRoutes(r chi.Router) {
	r.Post("/v1/coins/wallet", h.wallet)
	r.Post("/v1/coins/ledger", h.ledger)
	r.Post("/v1/coins/join", h.join)
	r.Post("/v1/coins/leave", h.leave)
	r.Post("/v1/coins/settings", h.settings)
	r.Post("/v1/coins/redeem", h.redeem)
}

// refusals gives every reason of B-BR-COIN-15 and -16 its stable code.
var refusals = map[domain.ExchangeReason]string{
	domain.ExchangeSuspended:     "suspended",
	domain.ExchangeFirst:         "first-exchange",
	domain.ExchangeBalance:       "insufficient",
	domain.ExchangePremiumActive: "premium-active",
	domain.ExchangeBankFull:      "premium-bank-full",
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusServiceUnavailable, "unavailable"
	var quota *QuotaError
	var refusal *app.ExchangeRefusal
	switch {
	case errors.As(err, &quota):
		status, code = http.StatusTooManyRequests, "quota"
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(quota.RetryAfter.Seconds())))))
	case errors.As(err, &refusal):
		if known := refusals[refusal.Reason]; known != "" {
			status, code = http.StatusConflict, known
		}
	case errors.Is(err, domain.ErrInvalid):
		status, code = http.StatusBadRequest, "invalid"
	case errors.Is(err, domain.ErrUnauthorized):
		status, code = http.StatusUnauthorized, "auth-required"
	case errors.Is(err, domain.ErrOff):
		code = "off"
	case errors.Is(err, domain.ErrDeviceInUse):
		status, code = http.StatusConflict, "device-in-use"
	case errors.Is(err, domain.ErrTermsOutdated):
		status, code = http.StatusConflict, "terms-outdated"
	case errors.Is(err, domain.ErrNotJoined):
		status, code = http.StatusConflict, "not-joined"
	case errors.Is(err, domain.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	}
	httpapi.WriteError(w, r, status, "coins."+code, "coins request unavailable or refused", nil)
}

func write(w http.ResponseWriter, r *http.Request, value any, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	raw, err := json.Marshal(value)
	if err != nil {
		fail(w, r, domain.ErrUnavailable)
		return
	}
	w.Header().Del("ETag")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

type session struct {
	FamilyID    string `json:"family_id"`
	AccessToken string `json:"access_token"`
}

func (s session) proof() session { return s }

// decode reads one bounded strict JSON object and restores the body, so that
// the signature check sees the transmitted bytes.
func decode(r *http.Request, dst any) error {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		return domain.ErrInvalid
	}
	raw, err := httpapi.ReadBody(r, maxBody)
	if err != nil || httpapi.DecodeJSON(raw, dst) != nil {
		return domain.ErrInvalid
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	return nil
}

// owner resolves the live account of the body's session.
func (h Handler) owner(r *http.Request, s session) (app.Principal, error) {
	if !domain.ValidID(s.FamilyID) || s.AccessToken == "" || len(s.AccessToken) > 512 {
		return app.Principal{}, domain.ErrInvalid
	}
	if h.Service == nil || h.Sessions == nil {
		return app.Principal{}, domain.ErrUnavailable
	}
	account, err := h.Sessions(r.Context(), s.FamilyID, s.AccessToken)
	if err != nil {
		return app.Principal{}, err
	}
	if !domain.ValidID(account) {
		return app.Principal{}, domain.ErrUnauthorized
	}
	return app.Principal{AccountID: account, FamilyID: s.FamilyID}, nil
}

// signer is the owner whose device signed the request, within the quota.
func (h Handler) signer(r *http.Request, s session) (app.Principal, error) {
	p, err := h.owner(r, s)
	if err != nil {
		return app.Principal{}, err
	}
	if h.SignedOwner == nil || h.Quota == nil {
		return app.Principal{}, domain.ErrUnavailable
	}
	if p.ContributorID, p.KeyID, err = h.SignedOwner(r, p.AccountID); err != nil {
		return app.Principal{}, err
	}
	return p, h.Quota(r.Context(), p.AccountID)
}

func (h Handler) wallet(w http.ResponseWriter, r *http.Request) {
	var in session
	if err := decode(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	p, err := h.owner(r, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	wallet, err := h.Service.Wallet(r.Context(), p)
	if wallet.Visits == nil {
		wallet.Visits = []app.VisitView{}
	}
	if wallet.Offers == nil {
		wallet.Offers = []app.OfferView{}
	}
	if wallet.OwnStationIDs == nil {
		wallet.OwnStationIDs = []string{}
	}
	write(w, r, wallet, err)
}

type ledgerPage struct {
	Items      []app.LedgerEntry `json:"items"`
	NextBefore *int64            `json:"next_before"`
}

func (h Handler) ledger(w http.ResponseWriter, r *http.Request) {
	var in struct {
		session
		Limit  *int   `json:"limit,omitempty"`
		Before *int64 `json:"before,omitempty"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	limit, before := defaultLedger, int64(0)
	if in.Limit != nil {
		limit = *in.Limit
	}
	if in.Before != nil {
		before = *in.Before
	}
	if limit < 1 || limit > maxLedger || (in.Before != nil && before < 1) {
		fail(w, r, domain.ErrInvalid)
		return
	}
	p, err := h.owner(r, in.session)
	if err != nil {
		fail(w, r, err)
		return
	}
	// One more entry than asked tells whether there is another page.
	entries, err := h.Service.Ledger(r.Context(), p, before, limit+1)
	page := ledgerPage{Items: entries}
	if len(entries) > limit {
		page.Items = entries[:limit]
		page.NextBefore = &page.Items[limit-1].Sequence
	}
	if page.Items == nil {
		page.Items = []app.LedgerEntry{}
	}
	write(w, r, page, err)
}

// proven is a command body that carries the account session.
type proven interface{ proof() session }

// command decodes and proves a signed request. check refuses a bad shape
// before either proof costs anything.
func command[T proven](h Handler, w http.ResponseWriter, r *http.Request, check func(T) bool, run func(context.Context, app.Principal, T) (any, error)) {
	var in T
	if err := decode(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if !check(in) {
		fail(w, r, domain.ErrInvalid)
		return
	}
	p, err := h.signer(r, in.proof())
	if err != nil {
		fail(w, r, err)
		return
	}
	value, err := run(r.Context(), p, in)
	write(w, r, value, err)
}

type joinRequest struct {
	session
	InstallationID string `json:"installation_id"`
	TermsVersion   string `json:"terms_version"`
}

func (h Handler) join(w http.ResponseWriter, r *http.Request) {
	command(h, w, r, func(in joinRequest) bool {
		return domain.InstallationDigest(in.InstallationID) != "" && domain.ValidTermsVersion(in.TermsVersion)
	}, func(ctx context.Context, p app.Principal, in joinRequest) (any, error) {
		return h.Service.Join(ctx, p, in.InstallationID, in.TermsVersion)
	})
}

func (h Handler) leave(w http.ResponseWriter, r *http.Request) {
	command(h, w, r, func(session) bool { return true }, func(ctx context.Context, p app.Principal, _ session) (any, error) {
		return h.Service.Leave(ctx, p)
	})
}

type settingsRequest struct {
	session
	ShowGuardian *bool `json:"show_guardian"`
}

func (h Handler) settings(w http.ResponseWriter, r *http.Request) {
	command(h, w, r, func(in settingsRequest) bool { return in.ShowGuardian != nil }, func(ctx context.Context, p app.Principal, in settingsRequest) (any, error) {
		return h.Service.SetGuardian(ctx, p, *in.ShowGuardian)
	})
}

type redeemRequest struct {
	session
	OperationID string `json:"operation_id"`
	Offer       string `json:"offer"`
}

func (h Handler) redeem(w http.ResponseWriter, r *http.Request) {
	command(h, w, r, func(in redeemRequest) bool {
		_, known := domain.FindOffer(in.Offer)
		return known && domain.ValidID(in.OperationID)
	}, func(ctx context.Context, p app.Principal, in redeemRequest) (any, error) {
		return h.Service.Redeem(ctx, p, in.OperationID, in.Offer)
	})
}
