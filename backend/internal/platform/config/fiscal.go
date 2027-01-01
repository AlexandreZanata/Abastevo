package config

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// keyFiscalEnabled opens the private Fiscal workspace (B-BR-FIS-190).
const keyFiscalEnabled = "ANPFUEL_FISCAL_ENABLED"

// keyFiscalAlertsEnabled lets the alert evaluator read the Fiscal health
// counts (B-BR-FIS-195). It is off in every environment.
const keyFiscalAlertsEnabled = "ANPFUEL_FISCAL_ALERTS_ENABLED"

const keyFiscalArchiveMonths = "ANPFUEL_FISCAL_ARCHIVE_RETENTION_MONTHS"

// FiscalSingleUse identifies a pool verified by the sandbox provisioner.
// Configuration alone cannot establish Stripe's completed-session limit.
const FiscalSingleUse = "single_use_v1"

// FiscalConfig uses Payment Links on a dedicated Stripe sandbox. No merchant
// key belongs on this API. Sales and maintenance have independent switches.
type FiscalConfig struct {
	// Enabled mounts the workspace and signed routes and announces them to
	// the panel. It opens neither issuance nor billing.
	Enabled bool
	// ArchiveMonths is how long a stored document must stay. Zero says that no
	// term was approved, and then nothing ever reaches its end.
	ArchiveMonths int
	Mode          string
	Sales         bool
	LinkPolicy    string
	Portal        string                             `json:"-"`
	Secret        string                             `json:"-"`
	Offers        map[string]CommercialStripeOffer   `json:"-"`
	ExtraLinks    map[string][]CommercialStripeOffer `json:"-"`
}

func (FiscalConfig) String() string     { return "[fiscal configuration]" }
func (v FiscalConfig) GoString() string { return v.String() }

// loadFiscalEnabled keeps the beta closed unless development or the value is
// explicit. An absent environment name also means development to the rest of
// the configuration; here it stays closed.
func loadFiscalEnabled(getenv func(string) (string, bool), cfg Config) (bool, error) {
	raw, _ := getenv(keyFiscalEnabled)
	switch strings.TrimSpace(raw) {
	case "false":
		return false, nil
	case "true":
		if !cfg.EnterpriseEnabled {
			return false, errors.New(keyFiscalEnabled + " requires the enterprise surface")
		}
		return true, nil
	case "":
		name, _ := getenv(keyEnv)
		return cfg.EnterpriseEnabled && cfg.Env == EnvDevelopment && strings.TrimSpace(name) == string(EnvDevelopment), nil
	default:
		return false, errors.New(keyFiscalEnabled + " must be true or false")
	}
}

// loadFiscalArchive reads the retention setting (B-BR-FIS-252). The product
// proposes no value: the term waits for legal advice, and zero is refused so
// that it cannot be mistaken for "delete now".
func loadFiscalArchive(getenv func(string) (string, bool)) (int, error) {
	raw, _ := getenv(keyFiscalArchiveMonths)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	months, err := strconv.Atoi(raw)
	if err != nil || months < 1 || months > 1200 || strconv.Itoa(months) != raw {
		return 0, errors.New(keyFiscalArchiveMonths + " must be a whole number of months from 1 to 1200, or absent")
	}
	return months, nil
}

func loadFiscal(getenv func(string) (string, bool), cfg Config) (FiscalConfig, error) {
	enabled, err := loadFiscalEnabled(getenv, cfg)
	if err != nil {
		return FiscalConfig{}, err
	}
	months, err := loadFiscalArchive(getenv)
	if err != nil {
		return FiscalConfig{}, err
	}
	read := func(s string) string { v, _ := getenv("ANPFUEL_FISCAL_" + s); return strings.TrimSpace(v) }
	bad := errors.New("ANPFUEL_FISCAL_* requires isolated development, unique sandbox links, portal and webhook")
	badPolicy := errors.New("ANPFUEL_FISCAL_LINK_POLICY must be single_use_v1 for sales or extra links")
	c := FiscalConfig{
		Enabled: enabled, ArchiveMonths: months, Mode: read("MODE"), LinkPolicy: read("LINK_POLICY"),
		Portal: read("PORTAL_URL"), Secret: read("WEBHOOK_SECRET"),
		Offers: make(map[string]CommercialStripeOffer), ExtraLinks: make(map[string][]CommercialStripeOffer),
	}
	switch read("SALES") {
	case "true":
		c.Sales = true
	case "", "false":
	default:
		return FiscalConfig{}, bad
	}
	if c.LinkPolicy != FiscalSingleUse && (c.Sales || c.LinkPolicy != "") {
		return FiscalConfig{}, badPolicy
	}
	for _, p := range []string{"STARTER", "BUSINESS", "SCALE"} {
		o := CommercialStripeOffer{PriceID: read(p + "_PRICE_ID"), PaymentLinkID: read(p + "_LINK_ID"), PaymentLinkURL: read(p + "_LINK_URL")}
		if !o.empty() {
			c.Offers[p] = o
		}
		raw := read(p + "_EXTRA_LINKS")
		if raw == "" {
			continue
		}
		if c.LinkPolicy != FiscalSingleUse {
			return FiscalConfig{}, badPolicy
		}
		if !o.complete() {
			return FiscalConfig{}, bad
		}
		for pair := range strings.SplitSeq(raw, ",") {
			id, url, ok := strings.Cut(pair, "=")
			if !ok || len(c.ExtraLinks[p]) >= 15 {
				return FiscalConfig{}, bad
			}
			c.ExtraLinks[p] = append(c.ExtraLinks[p], CommercialStripeOffer{
				PriceID: o.PriceID, PaymentLinkID: id, PaymentLinkURL: url,
			})
		}
	}
	if c.Mode == "" && !c.Sales && c.LinkPolicy == "" && c.Portal == "" && c.Secret == "" && len(c.Offers) == 0 {
		return FiscalConfig{Enabled: enabled, ArchiveMonths: months}, nil
	}
	token := regexp.MustCompile("^[A-Za-z0-9_]+$")
	valid := func(v, prefix string) bool {
		return strings.HasPrefix(v, prefix) && len(v) <= 255 && token.MatchString(v[len(prefix):])
	}
	if c.Mode != "test" || cfg.Env != EnvDevelopment || !cfg.EnterpriseEnabled || len(c.Offers) != 3 ||
		!valid(c.Portal, "https://billing.stripe.com/p/login/test_") || !valid(c.Secret, "whsec_") || len(c.Secret) < 20 ||
		c.Portal == cfg.Revendas.PortalURL || c.Portal == cfg.Pauta.PortalURL || c.Portal == cfg.CommercialAPI.StripePortalURL ||
		c.Secret == cfg.Revendas.WebhookSecret || c.Secret == cfg.Pauta.WebhookSecret || c.Secret == cfg.CommercialAPI.StripeWebhookSecret {
		return FiscalConfig{}, bad
	}
	seen := map[string]bool{}
	for _, original := range []CommercialStripeOffer{cfg.CommercialAPI.Starter, cfg.CommercialAPI.Business, cfg.CommercialAPI.Scale,
		{PriceID: cfg.Pauta.PriceID, PaymentLinkID: cfg.Pauta.PaymentLinkID, PaymentLinkURL: cfg.Pauta.PaymentLinkURL},
		{PriceID: cfg.Revendas.PriceID, PaymentLinkID: cfg.Revendas.PaymentLinkID, PaymentLinkURL: cfg.Revendas.PaymentLinkURL}} {
		seen[original.PriceID], seen[original.PaymentLinkID], seen[original.PaymentLinkURL] = true, true, true
	}
	claimLink := func(o CommercialStripeOffer) bool {
		if !valid(o.PaymentLinkID, "plink_") || !valid(o.PaymentLinkURL, "https://buy.stripe.com/test_") ||
			seen[o.PaymentLinkID] || seen[o.PaymentLinkURL] {
			return false
		}
		seen[o.PaymentLinkID], seen[o.PaymentLinkURL] = true, true
		return true
	}
	for p, o := range c.Offers {
		if !valid(o.PriceID, "price_") || seen[o.PriceID] || !claimLink(o) {
			return FiscalConfig{}, bad
		}
		seen[o.PriceID] = true
		for _, extra := range c.ExtraLinks[p] {
			if !claimLink(extra) {
				return FiscalConfig{}, bad
			}
		}
	}
	return c, nil
}
