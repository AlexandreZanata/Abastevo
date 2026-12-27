package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	keyDataVerifier     = "ANPFUEL_DATA_KEY_VERIFIER_SECRET"
	keyDataVerifierNext = "ANPFUEL_DATA_KEY_VERIFIER_SECRET_NEXT"
)

// CommercialAPIConfig configures the self-service Abastevo Commercial Data API
// (ADR-030). All switches default off; verifier secrets are strictly separate
// from ANPFUEL_CURSOR_SECRET (EMP-DATA-002). Billing follows Revendas'
// zero-API-key-in-pod Stripe Payment Link + signed webhook model.
type CommercialAPIConfig struct {
	Enabled             bool
	FreeSignupEnabled   bool
	Sales               bool
	BillingMode         string // "", "test", or "live"
	PortalOrigin        string
	VerifierSecret      []byte
	VerifierSecretNext  []byte
	CacheEntries        int
	CacheTTLSeconds     int
	AuthCacheTTLSeconds int
	SandboxRatePerMin   int
	StripeWebhookSecret string
	StripePortalURL     string
	Starter             CommercialStripeOffer
	Business            CommercialStripeOffer
	Scale               CommercialStripeOffer
}

// CommercialStripeOffer identifies one Stripe Payment Link subscription tier.
type CommercialStripeOffer struct {
	PriceID        string
	PaymentLinkID  string
	PaymentLinkURL string
}

func (o CommercialStripeOffer) empty() bool {
	return o.PriceID == "" && o.PaymentLinkID == "" && o.PaymentLinkURL == ""
}

func (o CommercialStripeOffer) complete() bool {
	return o.PriceID != "" && o.PaymentLinkID != "" && o.PaymentLinkURL != ""
}

func loadCommercialAPI(getenv func(string) (string, bool), env Environment) (CommercialAPIConfig, error) {
	val := func(suffix string) string {
		v, _ := getenv("ANPFUEL_DATA_API_" + suffix)
		return strings.TrimSpace(v)
	}
	flag := func(suffix string) (bool, error) {
		switch val(suffix) {
		case "", "false":
			return false, nil
		case "true":
			return true, nil
		default:
			return false, fmt.Errorf("invalid ANPFUEL_DATA_API_%s", suffix)
		}
	}
	intBound := func(suffix string, def, minV, maxV int) (int, error) {
		raw := val(suffix)
		if raw == "" {
			return def, nil
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < minV || n > maxV {
			return 0, fmt.Errorf("ANPFUEL_DATA_API_%s must be %d..%d", suffix, minV, maxV)
		}
		return n, nil
	}

	var c CommercialAPIConfig
	var err error
	if c.Enabled, err = flag("ENABLED"); err != nil {
		return CommercialAPIConfig{}, err
	}
	if c.FreeSignupEnabled, err = flag("FREE_SIGNUP_ENABLED"); err != nil {
		return CommercialAPIConfig{}, err
	}
	if c.Sales, err = flag("SALES"); err != nil {
		return CommercialAPIConfig{}, err
	}
	if c.CacheEntries, err = intBound("CACHE_ENTRIES", 512, 0, 10000); err != nil {
		return CommercialAPIConfig{}, err
	}
	if c.CacheTTLSeconds, err = intBound("CACHE_TTL_SECONDS", 120, 1, 3600); err != nil {
		return CommercialAPIConfig{}, err
	}
	if c.AuthCacheTTLSeconds, err = intBound("AUTH_CACHE_TTL_SECONDS", 20, 1, 30); err != nil {
		return CommercialAPIConfig{}, err
	}
	if c.SandboxRatePerMin, err = intBound("SANDBOX_RATE_PER_MIN", 30, 1, 300); err != nil {
		return CommercialAPIConfig{}, err
	}

	c.PortalOrigin = val("PORTAL_ORIGIN")
	if c.PortalOrigin == "" {
		c.PortalOrigin = "https://" + OwnedHost
	}
	parsedOrigin, err := url.Parse(c.PortalOrigin)
	if err != nil || (parsedOrigin.Scheme != "https" && (env != EnvDevelopment || parsedOrigin.Scheme != "http")) ||
		parsedOrigin.Host == "" || parsedOrigin.User != nil || parsedOrigin.RawQuery != "" ||
		parsedOrigin.Fragment != "" || (parsedOrigin.Path != "" && parsedOrigin.Path != "/") {
		return CommercialAPIConfig{}, errors.New("ANPFUEL_DATA_API_PORTAL_ORIGIN must be a valid origin")
	}
	c.PortalOrigin = parsedOrigin.Scheme + "://" + parsedOrigin.Host

	verifierRaw, _ := getenv(keyDataVerifier)
	verifierRaw = strings.TrimSpace(verifierRaw)
	if verifierRaw != "" {
		if len(verifierRaw) < 32 {
			return CommercialAPIConfig{}, errors.New("ANPFUEL_DATA_KEY_VERIFIER_SECRET must be at least 32 bytes")
		}
		c.VerifierSecret = []byte(verifierRaw)
	}
	verifierNextRaw, _ := getenv(keyDataVerifierNext)
	verifierNextRaw = strings.TrimSpace(verifierNextRaw)
	if verifierNextRaw != "" {
		if len(verifierNextRaw) < 32 {
			return CommercialAPIConfig{}, errors.New("ANPFUEL_DATA_KEY_VERIFIER_SECRET_NEXT must be at least 32 bytes")
		}
		c.VerifierSecretNext = []byte(verifierNextRaw)
	}
	if c.Enabled && len(c.VerifierSecret) < 32 {
		return CommercialAPIConfig{}, errors.New("ANPFUEL_DATA_KEY_VERIFIER_SECRET is required when ANPFUEL_DATA_API_ENABLED=true")
	}
	if !c.Enabled && (c.FreeSignupEnabled || c.Sales) {
		return CommercialAPIConfig{}, errors.New("ANPFUEL_DATA_API_ENABLED must be true for signup or sales")
	}

	c.BillingMode = val("BILLING_MODE")
	c.StripeWebhookSecret = val("STRIPE_WEBHOOK_SECRET")
	c.StripePortalURL = val("STRIPE_PORTAL_URL")
	c.Starter = CommercialStripeOffer{
		PriceID:        val("STARTER_PRICE_ID"),
		PaymentLinkID:  val("STARTER_LINK_ID"),
		PaymentLinkURL: val("STARTER_LINK_URL"),
	}
	c.Business = CommercialStripeOffer{
		PriceID:        val("BUSINESS_PRICE_ID"),
		PaymentLinkID:  val("BUSINESS_LINK_ID"),
		PaymentLinkURL: val("BUSINESS_LINK_URL"),
	}
	c.Scale = CommercialStripeOffer{
		PriceID:        val("SCALE_PRICE_ID"),
		PaymentLinkID:  val("SCALE_LINK_ID"),
		PaymentLinkURL: val("SCALE_LINK_URL"),
	}

	switch c.BillingMode {
	case "":
		if c.Sales || c.StripeWebhookSecret != "" || c.StripePortalURL != "" ||
			!c.Starter.empty() || !c.Business.empty() || !c.Scale.empty() {
			return CommercialAPIConfig{}, errors.New("commercial API billing configuration incomplete")
		}
	case "test", "live":
		if c.StripeWebhookSecret == "" || c.StripePortalURL == "" ||
			!c.Starter.complete() || !c.Business.complete() || !c.Scale.complete() {
			return CommercialAPIConfig{}, errors.New("commercial API billing configuration incomplete")
		}
	default:
		return CommercialAPIConfig{}, errors.New("invalid ANPFUEL_DATA_API_BILLING_MODE")
	}
	return c, nil
}
