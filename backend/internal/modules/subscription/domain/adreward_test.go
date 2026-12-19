package domain

import (
	"testing"
	"time"
)

// Brasília is UTC-3 all year since 2019; 03:00 UTC is local midnight.
var adNow = time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

func TestAdRewardPolicyDefaultsAndBounds(t *testing.T) {
	p := DefaultAdRewardPolicy()
	if p.RewardMinutes != 360 || p.DailyLimit != 4 || p.BankDays != 7 || !p.Valid() {
		t.Fatalf("defaults must be B-BR-ADS-03's 6 h, 4 a day, 7 days: %+v", p)
	}
	for name, bad := range map[string]AdRewardPolicy{
		"zero minutes":  {RewardMinutes: 0, DailyLimit: 4, BankDays: 7},
		"over one day":  {RewardMinutes: 1441, DailyLimit: 4, BankDays: 7},
		"zero daily":    {RewardMinutes: 360, DailyLimit: 0, BankDays: 7},
		"daily over 48": {RewardMinutes: 360, DailyLimit: 49, BankDays: 7},
		"zero bank":     {RewardMinutes: 360, DailyLimit: 4, BankDays: 0},
		"bank over 31":  {RewardMinutes: 360, DailyLimit: 4, BankDays: 32},
	} {
		if bad.Valid() {
			t.Fatalf("%s accepted", name)
		}
	}
	// A reward of a whole day still fits a one-day bank exactly.
	if !(AdRewardPolicy{RewardMinutes: 1440, DailyLimit: 1, BankDays: 1}).Valid() {
		t.Fatal("a reward equal to the bank must be valid")
	}
}

func TestAdDayFollowsBrasiliaMidnight(t *testing.T) {
	cases := []struct {
		at    time.Time
		day   string
		reset time.Time
	}{
		{time.Date(2026, 12, 19, 2, 59, 59, 0, time.UTC), "2026-12-18", time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)},
		{time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC), "2026-12-19", time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)},
		{adNow, "2026-12-19", time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		day, reset := AdDay(c.at)
		if day.Format(time.DateOnly) != c.day || !reset.Equal(c.reset) {
			t.Fatalf("%s: got %s resets %s", c.at, day.Format(time.DateOnly), reset)
		}
		if reset.Location() != time.UTC {
			t.Fatal("reset must be reported in UTC")
		}
	}
}

func TestAdAdmissionCountsOpenTicketsAgainstEveryLimit(t *testing.T) {
	p := DefaultAdRewardPolicy()
	cases := []struct {
		name   string
		ledger AdLedger
		want   AdReason
	}{
		{"fresh account", AdLedger{}, AdOK},
		{"three credited", AdLedger{CreditedToday: 3}, AdOK},
		{"daily limit", AdLedger{CreditedToday: 4}, AdDailyLimit},
		{"limit with an open ticket", AdLedger{CreditedToday: 3, OpenTickets: 1}, AdBusy},
		{"two open tickets", AdLedger{OpenTickets: AdMaxOpenTickets}, AdBusy},
		{"hourly issue limit", AdLedger{IssuedLastHour: AdHourlyTickets}, AdBusy},
		{"bank exactly fits one more", AdLedger{EarnedUntil: adNow.Add(7*24*time.Hour - 6*time.Hour)}, AdOK},
		{"bank full", AdLedger{EarnedUntil: adNow.Add(7*24*time.Hour - 5*time.Hour)}, AdBankFull},
		{"open ticket reserves bank", AdLedger{OpenTickets: 1, EarnedUntil: adNow.Add(7*24*time.Hour - 11*time.Hour)}, AdBankFull},
		{"past earned end is ignored", AdLedger{EarnedUntil: adNow.Add(-48 * time.Hour)}, AdOK},
	}
	for _, c := range cases {
		if got := p.Admission(c.ledger, adNow); got != c.want {
			t.Fatalf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestAdCreditStacksClampsAndRefuses(t *testing.T) {
	p := DefaultAdRewardPolicy()
	until, minutes, reason := p.Credit(AdLedger{}, adNow)
	if reason != AdOK || minutes != 360 || !until.Equal(adNow.Add(6*time.Hour)) {
		t.Fatalf("first credit: %s %d %s", until, minutes, reason)
	}
	// Stacks after the current ad-earned end, never after now alone.
	current := adNow.Add(10 * time.Hour)
	until, minutes, reason = p.Credit(AdLedger{CreditedToday: 2, EarnedUntil: current}, adNow)
	if reason != AdOK || minutes != 360 || !until.Equal(current.Add(6*time.Hour)) {
		t.Fatalf("stacked credit: %s %d %s", until, minutes, reason)
	}
	// A late callback that would cross the bank is cut to it, in whole minutes.
	current = adNow.Add(7*24*time.Hour - 90*time.Minute - 30*time.Second)
	until, minutes, reason = p.Credit(AdLedger{EarnedUntil: current}, adNow)
	if reason != AdOK || minutes != 90 || !until.Equal(current.Add(90*time.Minute)) || until.After(adNow.Add(7*24*time.Hour)) {
		t.Fatalf("clamped credit: %s %d %s", until, minutes, reason)
	}
	for name, ledger := range map[string]AdLedger{
		"daily limit":              {CreditedToday: 4},
		"bank full":                {EarnedUntil: adNow.Add(7 * 24 * time.Hour)},
		"under one minute of room": {EarnedUntil: adNow.Add(7*24*time.Hour - 30*time.Second)},
	} {
		until, minutes, reason := p.Credit(ledger, adNow)
		if reason == AdOK || minutes != 0 || !until.IsZero() {
			t.Fatalf("%s credited: %s %d %s", name, until, minutes, reason)
		}
	}
	// Open tickets never block the credit of a watched ad.
	if _, _, reason := p.Credit(AdLedger{OpenTickets: AdMaxOpenTickets, IssuedLastHour: AdHourlyTickets}, adNow); reason != AdOK {
		t.Fatal("open tickets refused a verified credit")
	}
}

func TestAdOfferIsHonestAndFailsClosed(t *testing.T) {
	p := DefaultAdRewardPolicy()
	earned := adNow.Add(3 * time.Hour)
	offer := p.Offer(AdLedger{CreditedToday: 1, EarnedUntil: earned}, adNow, true)
	if !offer.Enabled || !offer.CanRequest || offer.Reason != AdOK || offer.MinutesPerAd != 360 ||
		offer.DailyLimit != 4 || offer.CreditedToday != 1 || offer.EarnedUntil == nil || !offer.EarnedUntil.Equal(earned) ||
		!offer.DayResetsAt.Equal(time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("offer: %+v", offer)
	}
	past := p.Offer(AdLedger{EarnedUntil: adNow.Add(-time.Minute)}, adNow, true)
	if past.EarnedUntil != nil {
		t.Fatal("an ended ad-earned time must not be shown as current")
	}
	off := p.Offer(AdLedger{}, adNow, false)
	if off.Enabled || off.CanRequest || off.Reason != AdOff {
		t.Fatalf("off channel offered ads: %+v", off)
	}
	limited := p.Offer(AdLedger{CreditedToday: 4}, adNow, true)
	if limited.CanRequest || limited.Reason != AdDailyLimit {
		t.Fatalf("limit not shown: %+v", limited)
	}
}

func TestAdTicketViewDerivesExpiry(t *testing.T) {
	issued := adNow.Add(-10 * time.Minute)
	open := AdTicketRecord{ID: "11111111-1111-4111-8111-111111111111", State: AdTicketOpen, ExpiresAt: issued.Add(AdTicketLifetime)}
	if v := open.View(adNow); v.State != "open" || v.CreditedMinutes != 0 {
		t.Fatalf("open: %+v", v)
	}
	if v := open.View(issued.Add(AdTicketLifetime)); v.State != "expired" {
		t.Fatalf("expiry is exclusive: %+v", v)
	}
	credited := open
	credited.State, credited.CreditedMinutes = AdTicketCredited, 360
	if v := credited.View(adNow.Add(time.Hour)); v.State != "credited" || v.CreditedMinutes != 360 {
		t.Fatalf("credited: %+v", v)
	}
	refused := open
	refused.State = AdTicketRefused
	if v := refused.View(adNow); v.State != "refused" || v.CreditedMinutes != 0 {
		t.Fatalf("refused: %+v", v)
	}
}

func TestAdTransactionDigestIsStableAndScoped(t *testing.T) {
	a := AdTransactionDigest("abc123")
	if len(a) != 64 || a != AdTransactionDigest("abc123") || a == AdTransactionDigest("abc124") {
		t.Fatal("transaction digest must be a stable SHA-256 hex")
	}
	if a == StoreTokenDigest(ProviderPlay, "production", "com.abastevo", "abc123") {
		t.Fatal("ad digests must not collide with purchase keys")
	}
}

func TestAdsSourceMergesAsAdditivePremium(t *testing.T) {
	until := adNow.Add(6 * time.Hour)
	got := Evaluate(&Snapshot{AdValidUntil: until}, adNow, true)
	if got.State != Active || got.Reason != "verified-ads" || len(got.Capabilities) != len(PremiumCapabilities()) ||
		got.ValidUntil == nil || !got.ValidUntil.Equal(until) || len(got.Tiers) != 1 ||
		got.Tiers[0].Source != "ads" || got.Tiers[0].Tier != "PRO" || !got.Tiers[0].ValidUntil.Equal(until) {
		t.Fatalf("ads-only status: %+v", got)
	}
	if expired := Evaluate(&Snapshot{AdValidUntil: adNow}, adNow, true); len(expired.Capabilities) != 0 || len(expired.Tiers) != 0 {
		t.Fatal("ad-earned time is exclusive at its end")
	}
	if inactive := Evaluate(&Snapshot{AdValidUntil: until}, adNow, false); len(inactive.Capabilities) != 0 {
		t.Fatal("an inactive account kept ad-earned rights")
	}
	// Paid Play access keeps its own reason and end; ads add a second tier.
	paidUntil := adNow.Add(30 * 24 * time.Hour)
	paid := Evaluate(&Snapshot{State: Active, VerifiedAt: adNow, ValidUntil: paidUntil, AdValidUntil: until}, adNow, true)
	if paid.Reason != "verified" || !paid.ValidUntil.Equal(paidUntil) || len(paid.Tiers) != 2 || paid.Tiers[1].Source != "ads" {
		t.Fatalf("paid plus ads: %+v", paid)
	}
	if len(paid.Capabilities) != len(PremiumCapabilities()) {
		t.Fatal("capabilities duplicated across sources")
	}
	// An open-ended admin grant still reports no end.
	admin := Evaluate(&Snapshot{AdValidUntil: until, AdminCapabilities: PremiumCapabilities(), Tiers: []TierStatus{{Tier: "PRO", Source: "admin"}}}, adNow, true)
	if admin.ValidUntil != nil || len(admin.Tiers) != 2 {
		t.Fatalf("admin plus ads: %+v", admin)
	}
}
