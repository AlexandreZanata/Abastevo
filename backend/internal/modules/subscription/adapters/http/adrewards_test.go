package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/go-chi/chi/v5"
)

const adTicketID = "66666666-6666-4666-8666-666666666666"

type adProbe struct {
	principal app.Principal
	ticket    string
	operation string
	raw       string
	outcome   string
	err       error
	calls     int
}

func (a *adProbe) Offer(_ context.Context, p app.Principal, ticketID string) (domain.AdOffer, error) {
	a.calls++
	a.principal, a.ticket = p, ticketID
	return domain.DefaultAdRewardPolicy().Offer(domain.AdLedger{}, time.Now(), true), a.err
}

func (a *adProbe) IssueTicket(_ context.Context, p app.Principal, operationID string) (app.AdTicketIssue, error) {
	a.calls++
	a.principal, a.operation = p, operationID
	if a.err != nil {
		return app.AdTicketIssue{}, a.err
	}
	return app.AdTicketIssue{TicketID: adTicketID, ExpiresAt: time.Now().Add(30 * time.Minute)}, nil
}

func (a *adProbe) Callback(_ context.Context, raw string) (string, error) {
	a.calls++
	a.raw = raw
	return a.outcome, a.err
}

func adHandler(ads *adProbe, signed bool) Handler {
	h := handler(&apiProbe{})
	if ads != nil {
		h.Ads = ads
	}
	if signed {
		h.SignedOwner = func(_ *http.Request, account string) (string, string, error) {
			if account != owner {
				return "", "", domain.ErrUnauthorized
			}
			return "77777777-7777-4777-8777-777777777777", "88888888-8888-4888-8888-888888888888", nil
		}
	}
	return h
}

func TestAdOfferNeedsSessionAndReadsOwnTicket(t *testing.T) {
	ads := &adProbe{}
	h := adHandler(ads, false)
	if w := request(h, "/v1/premium/ad-rewards/offer", `{"family_id":"`+family+`","access_token":"wrong"}`); w.Code != 401 || ads.calls != 0 {
		t.Fatalf("offer without a live session: %d", w.Code)
	}
	if w := request(h, "/v1/premium/ad-rewards/offer", `{"family_id":"`+family+`","access_token":"synthetic-access","ticket_id":"x"}`); w.Code != 400 || ads.calls != 0 {
		t.Fatalf("malformed ticket: %d", w.Code)
	}
	w := request(h, "/v1/premium/ad-rewards/offer", `{"family_id":"`+family+`","access_token":"synthetic-access","ticket_id":"`+adTicketID+`"}`)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || ads.principal.AccountID != owner || ads.ticket != adTicketID {
		t.Fatalf("offer: %d %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"enabled", "minutes_per_ad", "daily_limit", "credited_today", "open_tickets", "can_request", "reason", "earned_until", "day_resets_at", "ticket"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("offer lacks %s: %s", key, w.Body.String())
		}
	}
	if len(body) != 10 {
		t.Fatalf("offer must carry exactly the contract fields: %s", w.Body.String())
	}
	if w := request(adHandler(nil, false), "/v1/premium/ad-rewards/offer", sessionBody()); w.Code != 503 {
		t.Fatalf("offer without a service: %d", w.Code)
	}
}

func TestAdTicketNeedsDeviceSignatureAndMapsLimits(t *testing.T) {
	body := `{"family_id":"` + family + `","access_token":"synthetic-access","operation_id":"` + operation + `"}`
	ads := &adProbe{}
	if w := request(adHandler(ads, false), "/v1/premium/ad-rewards/tickets", body); w.Code != 503 || ads.calls != 0 {
		t.Fatalf("ticket without signature verification: %d", w.Code)
	}
	w := request(adHandler(ads, true), "/v1/premium/ad-rewards/tickets", body)
	if w.Code != 200 || ads.operation != operation || ads.principal.ContributorID == "" || ads.principal.KeyID == "" ||
		!strings.Contains(w.Body.String(), `"ticket_id":"`+adTicketID+`"`) {
		t.Fatalf("ticket: %d %s %+v", w.Code, w.Body.String(), ads.principal)
	}
	if w := request(adHandler(ads, true), "/v1/premium/ad-rewards/tickets", strings.Replace(body, operation, "x", 1)); w.Code != 400 {
		t.Fatalf("bad operation: %d", w.Code)
	}
	reset := time.Now().Add(3 * time.Hour)
	limited := &adProbe{err: &app.AdRefusal{Reason: domain.AdDailyLimit, RetryAt: reset}}
	w = request(adHandler(limited, true), "/v1/premium/ad-rewards/tickets", body)
	retry, _ := strconv.Atoi(w.Header().Get("Retry-After"))
	if w.Code != 429 || !strings.Contains(w.Body.String(), "subscription.ad-daily-limit") || retry < 3*3600-5 || retry > 3*3600+1 {
		t.Fatalf("daily limit: %d %s retry=%d", w.Code, w.Body.String(), retry)
	}
	for err, code := range map[error]int{domain.ErrUnavailable: 503, domain.ErrUnauthorized: 401, domain.ErrInvalid: 400} {
		if w := request(adHandler(&adProbe{err: err}, true), "/v1/premium/ad-rewards/tickets", body); w.Code != code {
			t.Fatalf("%v: %d", err, w.Code)
		}
	}
}

func callback(h Handler, query string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	h.RegisterRoutes(router)
	r := httptest.NewRequest(http.MethodGet, adCallbackPath+"?"+query, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func TestAdCallbackPassesTheRawQueryAndAnswersForRetries(t *testing.T) {
	raw := "ad_network=1&ad_unit=1234567890&custom_data=a%2Fb&transaction_id=t&signature=MEUC-_x&key_id=1"
	ads := &adProbe{outcome: app.AdOutcomeDuplicate}
	w := callback(adHandler(ads, false), raw)
	if w.Code != 200 || ads.raw != raw || !strings.Contains(w.Body.String(), `"outcome":"duplicate"`) {
		t.Fatalf("callback must see the query exactly as sent: %d %q", w.Code, ads.raw)
	}
	for err, code := range map[error]int{domain.ErrInvalid: 400, domain.ErrUnavailable: 503} {
		if w := callback(adHandler(&adProbe{err: err}, false), raw); w.Code != code {
			t.Fatalf("%v: %d", err, w.Code)
		}
	}
	if w := callback(adHandler(nil, false), raw); w.Code != 503 {
		t.Fatalf("callback while off: %d", w.Code)
	}
	// AdMob calls with GET only.
	router := chi.NewRouter()
	adHandler(ads, false).RegisterRoutes(router)
	post := httptest.NewRecorder()
	router.ServeHTTP(post, httptest.NewRequest(http.MethodPost, adCallbackPath+"?"+raw, nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST callback: %d", post.Code)
	}
}
