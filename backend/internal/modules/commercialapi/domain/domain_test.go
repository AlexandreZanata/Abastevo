package domain_test

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
)

func TestCatalogPlansAndHistoryFloors(t *testing.T) {
	plans := domain.Catalog()
	if len(plans) != 4 {
		t.Fatalf("got %d plans, want 4", len(plans))
	}
	want := map[string][2]int64{
		domain.PlanDeveloper: {1000, 0},
		domain.PlanStarter:   {25000, 9990},
		domain.PlanBusiness:  {150000, 29990},
		domain.PlanScale:     {1000000, 99990},
	}
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	for _, p := range plans {
		pair, ok := want[p.Code]
		if !ok || p.MonthlyCalls != pair[0] || p.PriceCentavos != pair[1] {
			t.Fatalf("unexpected plan %+v", p)
		}
		floor := p.HistoryFloor(now)
		switch p.Code {
		case domain.PlanDeveloper:
			if floor != "2026-11-22" {
				t.Fatalf("developer floor=%s", floor)
			}
		case domain.PlanStarter:
			if floor != "2026-06-20" {
				t.Fatalf("starter floor=%s", floor)
			}
		case domain.PlanBusiness:
			if floor != "2024-12-20" {
				t.Fatalf("business floor=%s", floor)
			}
		case domain.PlanScale:
			if floor != "" {
				t.Fatalf("scale must have full history, got %s", floor)
			}
		}
	}
}

func TestKeyVerifierRotationAndRedaction(t *testing.T) {
	primary := []byte("0123456789abcdef0123456789abcdef")
	next := []byte("fedcba9876543210fedcba9876543210")
	if _, err := domain.NewKeyVerifier([]byte("short"), nil); err == nil {
		t.Fatal("expected short secret refusal")
	}
	vOld, err := domain.NewKeyVerifier(primary, nil)
	if err != nil {
		t.Fatal(err)
	}
	vOverlap, err := domain.NewKeyVerifier(next, primary)
	if err != nil {
		t.Fatal(err)
	}
	bearer, err := domain.NewBearer("11111111-1111-4111-8111-111111111111", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(bearer.String(), "aaaa") || strings.Contains(vOld.String(), "0123") {
		t.Fatal("secret leaked in string representation")
	}
	stored, err := vOld.Digest("ws-1", bearer)
	if err != nil {
		t.Fatal(err)
	}
	if !vOld.Matches("ws-1", bearer, stored) {
		t.Fatal("primary mismatch")
	}
	if vOld.Matches("ws-2", bearer, stored) {
		t.Fatal("cross-workspace digest matched")
	}
	if !vOverlap.Matches("ws-1", bearer, stored) {
		t.Fatal("rotation overlap secret must validate existing digest")
	}
	vRotated, err := domain.NewKeyVerifier(next, nil)
	if err != nil {
		t.Fatal(err)
	}
	if vRotated.Matches("ws-1", bearer, stored) {
		t.Fatal("retired secret must stop matching after overlap")
	}
}

func TestKeyCIDRAndScopes(t *testing.T) {
	cidrs, err := domain.NormalizeCIDRs([]string{"10.20.30.40", "192.168.1.5/24"})
	if err != nil {
		t.Fatal(err)
	}
	k := domain.KeyMetadata{Scopes: []string{domain.ScopeStations, domain.ScopePrices}, IPAllowlist: cidrs}
	if !k.AllowsIP(netip.MustParseAddr("10.20.30.40")) || !k.AllowsIP(netip.MustParseAddr("192.168.1.99")) {
		t.Fatal("allowed ip rejected")
	}
	if k.AllowsIP(netip.MustParseAddr("203.0.113.10")) {
		t.Fatal("disallowed ip accepted")
	}
	if !domain.IsSubsetScopes(k.Scopes, []string{domain.ScopePrices}) {
		t.Fatal("subset rejected")
	}
	if domain.IsSubsetScopes(k.Scopes, []string{domain.ScopeHistory}) {
		t.Fatal("widened scope accepted")
	}
}

func TestSubscriptionAccessPolicy(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	start := now.Add(-24 * time.Hour)
	end := now.Add(29 * 24 * time.Hour)

	active := domain.SubscriptionAccess("active", domain.PlanBusiness, true, false, start, end, 0, 29990, now)
	if !active.Active || active.PlanCode != domain.PlanBusiness {
		t.Fatalf("expected active business, got %+v", active)
	}
	cancelling := domain.SubscriptionAccess("active", domain.PlanStarter, true, true, start, end, 0, 9990, now)
	if !cancelling.Active || !cancelling.Cancelling || cancelling.PlanCode != domain.PlanStarter {
		t.Fatalf("cancelling within paid term must retain access: %+v", cancelling)
	}
	refunded := domain.SubscriptionAccess("active", domain.PlanScale, true, false, start, end, 99990, 99990, now)
	if refunded.Active || refunded.State != "reversed" || refunded.PlanCode != domain.PlanDeveloper {
		t.Fatalf("full refund must revoke paid plan immediately: %+v", refunded)
	}
	unbound := domain.SubscriptionAccess("active", domain.PlanBusiness, false, false, start, end, 0, 29990, now)
	if unbound.Active || unbound.PlanCode != domain.PlanDeveloper {
		t.Fatalf("unbound contract must never grant paid tier: %+v", unbound)
	}
}

func TestTermsDigestStable(t *testing.T) {
	d := domain.TermsDigest()
	if len(d) != 64 {
		t.Fatalf("unexpected digest length %d", len(d))
	}
}
