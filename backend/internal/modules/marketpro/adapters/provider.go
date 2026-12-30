package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/marketpro/domain"
	"github.com/stripe/stripe-go/v87"
)

const (
	scope     = "market_pro"
	returnURL = "https://abastevo.com.br/mercado/pro/?pagamento="
)

var errProvider = errors.New("market pro: Stripe unavailable")

type provider struct {
	cfg    Config
	client *http.Client
}

func newProvider(cfg Config) provider {
	return provider{cfg: cfg, client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (p provider) post(ctx context.Context, path string, params url.Values, key string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v1/"+path, strings.NewReader(params.Encode()))
	if err != nil {
		return errProvider
	}
	req.SetBasicAuth(p.cfg.SecretKey, "")
	req.Header.Set("Stripe-Version", stripe.APIVersion)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return errProvider
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result) != nil {
		return errProvider
	}
	return nil
}

func hosted(raw, host, path string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != host || u.User != nil || u.RawPath != "" {
		return false
	}
	// The provider selects the routing prefix. Bind the full remaining
	// path to the issued session, including its exact Checkout ID.
	if host == "checkout.stripe.com" {
		return len(u.Path) >= 3 && u.Path[0] == '/' && u.Path[1] >= 'a' && u.Path[1] <= 'z' &&
			strings.HasPrefix(path, "/pay/cs_") && u.Path[2:] == path
	}
	if u.Path == path {
		return true
	}
	if host != "billing.stripe.com" {
		return false
	}
	session, ok := strings.CutPrefix(u.Path, path+"/")
	return ok && session != "" && session != "." && session != ".." && !strings.ContainsAny(session, "/\\")
}

func (p provider) checkout(ctx context.Context, order string, expires int64) (string, string, error) {
	reference := scope + "_" + order
	fields := url.Values{
		"mode": {"subscription"}, "client_reference_id": {reference}, "allowed_payment_method_types[0]": {"card"},
		"line_items[0][price]": {p.cfg.PriceID}, "line_items[0][quantity]": {"1"}, "allow_promotion_codes": {"false"},
		"expires_at": {strconv.FormatInt(expires, 10)}, "success_url": {returnURL + "sucesso"}, "cancel_url": {returnURL + "cancelado"},
		"metadata[app]": {"abastevo"}, "metadata[abastevo_billing_scope]": {scope},
		"subscription_data[metadata][app]": {"abastevo"}, "subscription_data[metadata][abastevo_billing_scope]": {scope},
	}
	var s stripe.CheckoutSession
	if err := p.post(ctx, "checkout/sessions", fields, reference, &s); err != nil {
		return "", "", err
	}
	if !ref(s.ID, "cs_") || s.Object != "checkout.session" || s.Livemode != p.cfg.Live || s.ClientReferenceID != reference ||
		!ours(s.Metadata) || s.Status != "open" || s.Mode != "subscription" || s.Currency != "brl" || s.AmountTotal != domain.Price ||
		len(s.PaymentMethodTypes) != 1 || s.PaymentMethodTypes[0] != "card" ||
		s.ExpiresAt != expires || !hosted(s.URL, "checkout.stripe.com", "/pay/"+s.ID) {
		return "", "", errProvider
	}
	return s.ID, s.URL, nil
}

func (p provider) portal(ctx context.Context, customer string) (string, error) {
	fields := url.Values{"customer": {customer}, "configuration": {p.cfg.PortalConfigID}, "return_url": {returnURL + "portal"}}
	var s stripe.BillingPortalSession
	if err := p.post(ctx, "billing_portal/sessions", fields, "", &s); err != nil {
		return "", err
	}
	if s.Object != "billing_portal.session" || s.Livemode != p.cfg.Live || s.Customer != customer ||
		s.Configuration == nil || s.Configuration.ID != p.cfg.PortalConfigID || !hosted(s.URL, "billing.stripe.com", "/p/session") {
		return "", errProvider
	}
	return s.URL, nil
}
