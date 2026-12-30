package config

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestFiscalBetaOnlyIsolatedTestLinks(t *testing.T) {
	e := map[string]string{}
	lookup := func(k string) (string, bool) { v, ok := e[strings.TrimPrefix(k, "ANPFUEL_FISCAL_")]; return v, ok }
	active := Config{Env: EnvDevelopment, EnterpriseEnabled: true}
	if cfg, err := loadFiscal(lookup, active); err != nil || cfg.Mode != "" || cfg.Sales {
		t.Fatal("unsafe defaults")
	}
	e["MODE"] = "test"
	e["SALES"] = "true"
	e["LINK_POLICY"] = "single_use_v1"
	e["WEBHOOK_SECRET"] = "whsec_" + strings.Repeat("s", 32)
	e["PORTAL_URL"] = "https://billing.stripe.com/p/login/test_Test"
	for _, p := range []string{"STARTER", "BUSINESS", "SCALE"} {
		e[p+"_PRICE_ID"] = "price_" + p
		e[p+"_LINK_ID"] = "plink_" + p
		e[p+"_LINK_URL"] = "https://buy.stripe.com/test_" + p
	}
	c, err := loadFiscal(lookup, active)
	if err != nil || !c.Sales || len(c.Offers) != 3 {
		t.Fatal("invalid provider configuration", err)
	}
	for key, value := range map[string]string{"MODE": "live", "SALES": "yes", "PORTAL_URL": "https://billing.stripe.com/p/login/notTest", "STARTER_LINK_URL": "https://buy.stripe.com/test_foo?redirect=other", "BUSINESS_PRICE_ID": e["SCALE_PRICE_ID"], "SCALE_LINK_ID": "", "WEBHOOK_SECRET": "absent"} {
		old := e[key]
		e[key] = value
		if _, err := loadFiscal(lookup, active); err == nil {
			t.Error("accepted", key)
		}
		e[key] = old
	}
	for _, cfg := range []Config{{Env: EnvDevelopment}, {Env: EnvProduction, EnterpriseEnabled: true}, {Env: EnvDevelopment, EnterpriseEnabled: true, Revendas: RevendasConfig{WebhookSecret: e["WEBHOOK_SECRET"]}}} {
		if _, err := loadFiscal(lookup, cfg); err == nil {
			t.Error("accepted unsafe env or shared webhook")
		}
	}
	if strings.Contains((Config{Fiscal: c}).LogValue().String(), c.Secret) {
		t.Fatal("disclosed secret")
	}
}

// B-BR-FIS-026. Legacy links may receive delayed events while sales are off.
func TestFiscalLinkPolicy(t *testing.T) {
	const prefix = "ANPFUEL_FISCAL_"
	active := Config{Env: EnvDevelopment, EnterpriseEnabled: true}
	for _, key := range []string{"LINK_POLICY", "STARTER_EXTRA_LINKS"} {
		if _, err := loadFiscal(envFunc(map[string]string{prefix + key: "single_use_v1"}), active); err == nil {
			t.Fatal("ignored partial fiscal settings")
		}
	}
	e := map[string]string{
		prefix + "MODE": "test", prefix + "WEBHOOK_SECRET": "whsec_" + strings.Repeat("s", 32),
		prefix + "PORTAL_URL": "https://billing.stripe.com/p/login/test_portal",
	}
	for _, plan := range []string{"STARTER", "BUSINESS", "SCALE"} {
		e[prefix+plan+"_PRICE_ID"] = "price_" + plan
		e[prefix+plan+"_LINK_ID"] = "plink_" + plan
		e[prefix+plan+"_LINK_URL"] = "https://buy.stripe.com/test_" + plan
	}
	const policy, sales, extra = prefix + "LINK_POLICY", prefix + "SALES", prefix + "STARTER_EXTRA_LINKS"
	check := func(want bool) FiscalConfig {
		t.Helper()
		c, err := loadFiscal(envFunc(e), active)
		if (err == nil) != want {
			t.Fatalf("fiscal admission = %t, want %t", err == nil, want)
		}
		if err != nil && (c.Sales || c.Secret != "" || len(c.Offers) > 0 || len(c.ExtraLinks) > 0 || strings.Contains(err.Error(), "plink_") || strings.Contains(err.Error(), "stripe.com")) {
			t.Fatal("partial or disclosed invalid settings")
		}
		return c
	}
	if c := check(true); c.LinkPolicy != "" || c.Sales || len(c.ExtraLinks) > 0 || len(c.Offers) != 3 {
		t.Fatal("expected legacy reception only")
	}
	e[policy] = "unknown"
	check(false)
	delete(e, policy)
	e[sales] = "true"
	check(false)
	e[sales] = "false"
	const pair = "plink_x=https://buy.stripe.com/test_x"
	e[extra] = pair
	check(false)
	e[policy] = "single_use_v1"
	if c := check(true); c.LinkPolicy != FiscalSingleUse || c.Sales || len(c.ExtraLinks["STARTER"]) != 1 {
		t.Fatal("expected single-use reception with sales stopped")
	}
	e[sales] = "true"
	delete(e, extra)
	if c := check(true); c.LinkPolicy != FiscalSingleUse || !c.Sales || len(c.ExtraLinks["STARTER"]) != 0 {
		t.Fatal("one slot per plan should be allowed")
	}
	for _, raw := range []string{
		"plink_x", "=https://buy.stripe.com/test_x", "plink_x=", "plink_x==https://buy.stripe.com/test_x",
		"price_x=https://buy.stripe.com/test_x", "plink_@x=https://buy.stripe.com/test_x",
		"plink_x=https://buy.stripe.com.evil.invalid/test_x", "plink_x=https://buy.stripe.com/x",
		"plink_x=http://buy.stripe.com/test_x", pair + "?client_reference_id=x", pair + "#x", pair + "/x",
		pair + ",", "," + pair, pair + ", " + pair, pair + ",," + pair, pair + strings.Repeat("x", 256),
		"plink_STARTER=https://buy.stripe.com/test_x", "plink_x=https://buy.stripe.com/test_BUSINESS",
		pair + ",plink_x=https://buy.stripe.com/test_y", pair + ",plink_y=https://buy.stripe.com/test_x",
	} {
		e[extra] = raw
		check(false)
	}
	e[extra] = pair
	for _, raw := range []string{"plink_x=https://buy.stripe.com/test_y", "plink_y=https://buy.stripe.com/test_x"} {
		e[prefix+"SCALE_EXTRA_LINKS"] = raw
		check(false)
	}
	delete(e, prefix+"SCALE_EXTRA_LINKS")
	for _, other := range []Config{
		{Revendas: RevendasConfig{PaymentLinkID: "plink_x"}},
		{Pauta: PautaConfig{PaymentLinkURL: "https://buy.stripe.com/test_x"}},
		{CommercialAPI: CommercialAPIConfig{Business: CommercialStripeOffer{PaymentLinkID: "plink_x"}}},
		{CommercialAPI: CommercialAPIConfig{Starter: CommercialStripeOffer{PaymentLinkURL: "https://buy.stripe.com/test_x"}}},
		{CommercialAPI: CommercialAPIConfig{Scale: CommercialStripeOffer{PriceID: "price_SCALE"}}},
		{Revendas: RevendasConfig{PortalURL: e[prefix+"PORTAL_URL"]}},
	} {
		other.Env, other.EnterpriseEnabled = EnvDevelopment, true
		if _, err := loadFiscal(envFunc(e), other); err == nil {
			t.Fatal("reused another product's checkout configuration")
		}
	}
	var slots []string
	for i := range 15 {
		slots = append(slots, fmt.Sprintf("plink_%d=https://buy.stripe.com/test_%d", i, i))
	}
	e[extra] = strings.Join(slots, ",")
	c := check(true)
	if len(c.ExtraLinks["STARTER"]) != 15 || c.Offers["STARTER"].PaymentLinkID != "plink_STARTER" {
		t.Fatal("miscounted primary or extra links")
	}
	for i, offer := range c.ExtraLinks["STARTER"] {
		if offer.PriceID != "price_STARTER" || offer.PaymentLinkID+"="+offer.PaymentLinkURL != slots[i] {
			t.Fatal("changed extra link order, price or identity")
		}
	}
	encoded, err := json.Marshal(c)
	out := string(encoded) + fmt.Sprintf("%+v %#v", c, c) + (Config{Fiscal: c}).LogValue().String()
	if err != nil || strings.Contains(out, "plink_") || strings.Contains(out, "stripe.com") || strings.Contains(out, c.Secret) {
		t.Fatal("private checkout configuration escaped")
	}
	e[extra] += "," + pair
	check(false)
}

// B-BR-FIS-190. The beta opens only by an explicit development environment or
// an explicit value; neither choice touches issuance or billing.
func TestFiscalSwitch(t *testing.T) {
	enterprise := map[string]string{}
	for _, tc := range []struct {
		name          string
		env, value    string
		off, closed   bool
		enabled, fail bool
	}{
		{name: "nothing configured", closed: true},
		{name: "unnamed environment"},
		{name: "explicit development", env: "development", enabled: true},
		{name: "development without enterprise", env: "development", off: true},
		{name: "development closed", env: "development", value: "false"},
		{name: "staging", env: "staging"},
		{name: "production", env: "production"},
		{name: "staging opened", env: "staging", value: "true", enabled: true},
		{name: "production opened", env: "production", value: "true", enabled: true},
		{name: "opened without enterprise", env: "production", value: "true", off: true, fail: true},
		{name: "unknown value", env: "development", value: "synthetic-secret", fail: true},
		{name: "ambiguous value", env: "development", value: "1", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clear(enterprise)
			if tc.env != "" {
				enterprise[keyEnv] = tc.env
			}
			if tc.value != "" {
				enterprise[keyFiscalEnabled] = tc.value
			}
			cfg := Config{Env: Environment(tc.env), EnterpriseEnabled: !tc.off && !tc.closed}
			if tc.env == "" {
				cfg.Env = EnvDevelopment
			}
			c, err := loadFiscal(envFunc(enterprise), cfg)
			if (err != nil) != tc.fail || c.Enabled != tc.enabled || c.Mode != "" || c.Sales {
				t.Fatalf("enabled %t, error %v", c.Enabled, err)
			}
			if err != nil && (!strings.Contains(err.Error(), keyFiscalEnabled) || strings.Contains(err.Error(), "synthetic-secret")) {
				t.Fatal("unclear or disclosing refusal")
			}
		})
	}
	cfg, err := load(envFunc(map[string]string{}))
	if err != nil || cfg.Fiscal.Enabled {
		t.Fatal("empty configuration opened Fiscal", err)
	}
}

// B-BR-FIS-252. The product proposes no retention term. An unclear one stops
// the process instead of looking like "delete now".
func TestFiscalArchiveTermIsASetting(t *testing.T) {
	value, set := "", false
	lookup := func(k string) (string, bool) {
		if k == keyFiscalArchiveMonths {
			return value, set
		}
		return "", false
	}
	if c, err := loadFiscal(lookup, Config{Env: EnvProduction, EnterpriseEnabled: true}); err != nil || c.ArchiveMonths != 0 || c.Enabled {
		t.Fatal("a term exists without a decision", c.ArchiveMonths, err)
	}
	set = true
	for raw, months := range map[string]int{"1": 1, "60": 60, "1200": 1200, " 60 ": 60} {
		value = raw
		if c, err := loadFiscal(lookup, Config{Env: EnvDevelopment, EnterpriseEnabled: true}); err != nil || c.ArchiveMonths != months {
			t.Error(raw, c.ArchiveMonths, err)
		}
	}
	for _, raw := range []string{"0", "-1", "1201", "5 years", "060", "+60", "60.5"} {
		value = raw
		if _, err := loadFiscal(lookup, Config{Env: EnvDevelopment, EnterpriseEnabled: true}); err == nil {
			t.Error("accepted", raw)
		}
	}
}

// B-BR-FIS-284. Fresh cursor keys cannot recover previously allocated
// references after a restart. A closed workspace can keep the old fallback.
func TestFiscalRequiresExplicitStatementKey(t *testing.T) {
	for _, mode := range []string{"explicit", "development default"} {
		t.Run(mode, func(t *testing.T) {
			e := map[string]string{keyEnterpriseEnabled: "true"}
			if mode == "explicit" {
				e[keyFiscalEnabled] = "true"
			} else {
				e[keyEnv] = string(EnvDevelopment)
			}
			for _, kind := range []string{"absent", "empty", "short", "blank"} {
				switch kind {
				case "absent":
					delete(e, keyCursorSecret)
				case "empty":
					e[keyCursorSecret] = ""
				case "short":
					e[keyCursorSecret] = strings.Repeat("x", 31)
				case "blank":
					e[keyCursorSecret] = strings.Repeat(" \t", 16)
				}
				_, err := load(envFunc(e))
				if err == nil || !strings.Contains(err.Error(), keyCursorSecret) || strings.Contains(err.Error(), "xxx") {
					t.Errorf("unsafe Fiscal cursor configuration with %s key", kind)
				}
			}
			e[keyCursorSecret] = " " + strings.Repeat("x", 30) + " "
			first, err := load(envFunc(e))
			if err != nil || !first.Fiscal.Enabled || string(first.CursorSecret) != e[keyCursorSecret] {
				t.Fatal("explicit statement key not retained")
			}
			delete(e, keyCursorSecret)
			e[keyFiscalEnabled] = "false"
			off, err := load(envFunc(e))
			if err != nil || off.Fiscal.Enabled || len(off.CursorSecret) < 32 {
				t.Fatal("closed Fiscal broke cursor generation")
			}
		})
	}
}
