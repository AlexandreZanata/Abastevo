package http

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// AdService earns Premium time from verified rewarded ads
// (docs/product/payments/rewarded-ads.md); application.AdRewards implements it.
type AdService interface {
	Offer(ctx context.Context, p app.Principal, ticketID string) (domain.AdOffer, error)
	IssueTicket(ctx context.Context, p app.Principal, operationID string) (app.AdTicketIssue, error)
	Callback(ctx context.Context, rawQuery string) (string, error)
}

// adCallbackPath is the SSV callback URL entered in AdMob.
const adCallbackPath = "/v1/premium/ad-rewards/verify"

func (h Handler) registerAdRoutes(r chi.Router) {
	r.Post("/v1/premium/ad-rewards/offer", h.adOffer)
	r.Post("/v1/premium/ad-rewards/tickets", h.adTicket)
	r.Get(adCallbackPath, h.adCallback)
}

func (h Handler) adOffer(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
		TicketID    string `json:"ticket_id,omitempty"`
	}
	if _, err := readPremium(r, &dto); err != nil {
		premiumError(w, r, err)
		return
	}
	if dto.TicketID != "" && !domain.ValidID(dto.TicketID) {
		premiumError(w, r, domain.ErrInvalid)
		return
	}
	p, err := h.principal(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		premiumError(w, r, err)
		return
	}
	if h.Ads == nil {
		premiumError(w, r, domain.ErrUnavailable)
		return
	}
	offer, err := h.Ads.Offer(r.Context(), p, dto.TicketID)
	if err != nil {
		premiumError(w, r, err)
		return
	}
	writePremium(w, r, offer)
}

func (h Handler) adTicket(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		FamilyID    string `json:"family_id"`
		AccessToken string `json:"access_token"`
		OperationID string `json:"operation_id"`
	}
	if _, err := readPremium(r, &dto); err != nil {
		premiumError(w, r, err)
		return
	}
	if !domain.ValidID(dto.OperationID) {
		premiumError(w, r, domain.ErrInvalid)
		return
	}
	p, err := h.principal(r.Context(), dto.FamilyID, dto.AccessToken)
	if err != nil {
		premiumError(w, r, err)
		return
	}
	if h.SignedOwner == nil || h.Ads == nil {
		premiumError(w, r, domain.ErrUnavailable)
		return
	}
	p.ContributorID, p.KeyID, err = h.SignedOwner(r, p.AccountID)
	if err != nil {
		premiumError(w, r, err)
		return
	}
	issue, err := h.Ads.IssueTicket(r.Context(), p, dto.OperationID)
	var refusal *app.AdRefusal
	if errors.As(err, &refusal) {
		seconds := math.Ceil(time.Until(refusal.RetryAt).Seconds())
		w.Header().Set("Retry-After", strconv.Itoa(int(min(max(seconds, 1), 7*24*3600))))
		httpapi.WriteError(w, r, http.StatusTooManyRequests, "subscription.ad-"+string(refusal.Reason), "no more rewarded ads now", nil)
		return
	}
	if err != nil {
		premiumError(w, r, err)
		return
	}
	writePremium(w, r, issue)
}

// adCallback answers AdMob's SSV callback (B-BR-ADS-05): 200 for every
// verified callback, credited or not, so AdMob stops retrying; 400 for a bad
// signature or shape; 503 when off or a dependency failed, so AdMob retries.
func (h Handler) adCallback(w http.ResponseWriter, r *http.Request) {
	if h.Ads == nil {
		premiumError(w, r, domain.ErrUnavailable)
		return
	}
	outcome, err := h.Ads.Callback(r.Context(), r.URL.RawQuery)
	if err != nil {
		premiumError(w, r, err)
		return
	}
	writePremium(w, r, struct {
		Outcome string `json:"outcome"`
	}{outcome})
}
