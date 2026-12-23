package domain

import (
	"errors"
	"testing"
	"time"
)

const (
	coinWeek = 7 * 24 * time.Hour
	coinBank = 31 * 24 * time.Hour
)

// B-BR-COIN-16: time is added to the later of now and the current end and
// never reaches past the bank.
func TestExtendCoinEnd(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name           string
		current        time.Time
		duration, bank time.Duration
		want           time.Time
		err            error
	}{
		{"first", time.Time{}, coinWeek, coinBank, now.Add(coinWeek), nil},
		{"ended", now.Add(-time.Second), coinWeek, coinBank, now.Add(coinWeek), nil},
		{"ends now", now, coinWeek, coinBank, now.Add(coinWeek), nil},
		{"running", now.Add(time.Hour), coinWeek, coinBank, now.Add(coinWeek + time.Hour), nil},
		{"exactly the bank", now.Add(coinBank - coinWeek), coinWeek, coinBank, now.Add(coinBank), nil},
		{"past the bank", now.Add(coinBank - coinWeek + time.Nanosecond), coinWeek, coinBank, time.Time{}, ErrCoinBank},
		{"nothing", time.Time{}, 0, coinBank, time.Time{}, ErrInvalid},
		{"negative", time.Time{}, -coinWeek, coinBank, time.Time{}, ErrInvalid},
		{"bank below the offer", time.Time{}, coinWeek, coinWeek - 1, time.Time{}, ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ExtendCoinEnd(c.current, now, c.duration, c.bank)
			if !errors.Is(err, c.err) || !got.Equal(c.want) {
				t.Fatalf("got %v %v want %v %v", got, err, c.want, c.err)
			}
		})
	}
}

func TestCoinsSourceMergesAsAdditivePremium(t *testing.T) {
	until := adNow.Add(coinWeek)
	got := Evaluate(&Snapshot{CoinValidUntil: until}, adNow, true)
	if got.State != Active || got.Reason != "verified-coins" || len(got.Capabilities) != len(PremiumCapabilities()) ||
		got.ValidUntil == nil || !got.ValidUntil.Equal(until) || len(got.Tiers) != 1 || got.Tiers[0].Source != SourceCoins || got.Tiers[0].Tier != "PRO" {
		t.Fatalf("coins only: %+v", got)
	}
	if ended := Evaluate(&Snapshot{CoinValidUntil: adNow}, adNow, true); len(ended.Capabilities) != 0 || len(ended.Tiers) != 0 {
		t.Fatal("coin time is exclusive at its end")
	}
	if inactive := Evaluate(&Snapshot{CoinValidUntil: until}, adNow, false); len(inactive.Capabilities) != 0 {
		t.Fatal("an inactive account kept coin time")
	}
	// Ads, coins and a purchase are three sources; none changes another.
	ads, paidUntil := adNow.Add(6*time.Hour), adNow.Add(30*24*time.Hour)
	all := Evaluate(&Snapshot{State: Active, VerifiedAt: adNow, ValidUntil: paidUntil, AdValidUntil: ads, CoinValidUntil: until}, adNow, true)
	if all.Reason != "verified" || !all.ValidUntil.Equal(paidUntil) || len(all.Tiers) != 3 ||
		all.Tiers[1].Source != SourceAds || !all.Tiers[1].ValidUntil.Equal(ads) || all.Tiers[2].Source != SourceCoins || !all.Tiers[2].ValidUntil.Equal(until) ||
		len(all.Capabilities) != len(PremiumCapabilities()) {
		t.Fatalf("three sources: %+v", all)
	}
	// A lapsed purchase does not end coin time, and an open-ended admin grant
	// still reports no end.
	if lapsed := Evaluate(&Snapshot{State: Expired, ValidUntil: adNow.Add(-time.Hour), CoinValidUntil: until}, adNow, true); len(lapsed.Capabilities) != len(PremiumCapabilities()) || !lapsed.ValidUntil.Equal(until) {
		t.Fatalf("lapsed purchase: %+v", lapsed)
	}
	// A purchase that gives no access gives no date either.
	for name, purchase := range map[string]Snapshot{
		"revoked": {State: Revoked, VerifiedAt: adNow}, "hold": {State: Hold, VerifiedAt: adNow}, "paused": {State: Paused, VerifiedAt: adNow},
		"pending": {State: Pending, VerifiedAt: adNow}, "retired": {State: Active, VerifiedAt: adNow, Retired: true}, "stale": {State: Active},
	} {
		purchase.ValidUntil = adNow.Add(300 * 24 * time.Hour)
		for source, change := range map[string]func(*Snapshot){
			"coins": func(s *Snapshot) { s.CoinValidUntil = until }, "ads": func(s *Snapshot) { s.AdValidUntil = until },
			"web":   func(s *Snapshot) { s.WebCapabilities, s.WebValidUntil = PremiumCapabilities(), until },
			"admin": func(s *Snapshot) { s.AdminCapabilities, s.AdminValidUntil = PremiumCapabilities(), until },
		} {
			s := purchase
			change(&s)
			if got := Evaluate(&s, adNow, true); got.State != Active || got.ValidUntil == nil || !got.ValidUntil.Equal(until) {
				t.Errorf("%s purchase with %s: %s until %v, want %v", name, source, got.State, got.ValidUntil, until)
			}
		}
		if got := Evaluate(&purchase, adNow, true); len(got.Capabilities) != 0 || got.ValidUntil == nil || !got.ValidUntil.Equal(purchase.ValidUntil) {
			t.Errorf("%s purchase alone lost its own date: %+v", name, got)
		}
	}
	admin := Evaluate(&Snapshot{CoinValidUntil: until, AdminCapabilities: PremiumCapabilities(), Tiers: []TierStatus{{Tier: "PRO", Source: "admin"}}}, adNow, true)
	if admin.ValidUntil != nil || len(admin.Tiers) != 2 {
		t.Fatalf("admin plus coins: %+v", admin)
	}
}
