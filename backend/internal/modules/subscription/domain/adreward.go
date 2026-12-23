package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
	_ "time/tzdata" // The day of B-BR-ADS-03 must not depend on the host's zone files.
)

// Rewarded ads (docs/product/payments/rewarded-ads.md, B-BR-ADS-01..11):
// verified ads earn time-limited Premium, an additive source of the same PRO
// bundle. These rules decide every amount and limit from the server clock.

// Ticket bounds of B-BR-ADS-04 and the retention of B-BR-ADS-10.
const (
	AdTicketLifetime  = 30 * time.Minute
	AdMaxOpenTickets  = 2
	AdHourlyTickets   = 20
	AdTicketRetention = 30 * 24 * time.Hour
	// AdDayZone is the calendar of the daily limit (Brasília time).
	AdDayZone = "America/Sao_Paulo"
	// SourceAds names the ad-earned tier in the status read.
	SourceAds = "ads"
)

// AdRewardPolicy is the configurable rule of B-BR-ADS-03.
type AdRewardPolicy struct {
	RewardMinutes int
	DailyLimit    int
	BankDays      int
}

// DefaultAdRewardPolicy is the recommended rule: 6 h per ad, 4 ads a day,
// at most 7 days ahead.
func DefaultAdRewardPolicy() AdRewardPolicy {
	return AdRewardPolicy{RewardMinutes: 360, DailyLimit: 4, BankDays: 7}
}

// Valid bounds each value and requires one reward to fit the bank.
func (p AdRewardPolicy) Valid() bool {
	return p.RewardMinutes >= 1 && p.RewardMinutes <= 1440 &&
		p.DailyLimit >= 1 && p.DailyLimit <= 48 &&
		p.BankDays >= 1 && p.BankDays <= 31 &&
		p.reward() <= p.bank()
}

func (p AdRewardPolicy) reward() time.Duration { return time.Duration(p.RewardMinutes) * time.Minute }
func (p AdRewardPolicy) bank() time.Duration   { return time.Duration(p.BankDays) * 24 * time.Hour }

var adZone = func() *time.Location {
	loc, err := time.LoadLocation(AdDayZone)
	if err != nil {
		panic("subscription: embedded zone " + AdDayZone + " unavailable")
	}
	return loc
}()

// AdDay returns the Brasília calendar day of now, as a UTC midnight date for
// storage, and the UTC instant the next day starts.
func AdDay(now time.Time) (time.Time, time.Time) {
	local := now.In(adZone)
	y, m, d := local.Date()
	next := time.Date(y, m, d+1, 0, 0, 0, 0, adZone).UTC()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), next
}

// AdReason explains whether another ad may start (wire values of the offer).
type AdReason string

const (
	AdOK         AdReason = "ok"
	AdDailyLimit AdReason = "daily-limit"
	AdBankFull   AdReason = "bank-full"
	AdBusy       AdReason = "busy"
	AdOff        AdReason = "off"
)

// AdLedger is what the store reads for one account under its lock.
type AdLedger struct {
	CreditedToday  int
	OpenTickets    int
	IssuedLastHour int
	// EarnedUntil is the current ad-earned end; zero when there is none.
	EarnedUntil time.Time
}

func (l AdLedger) start(now time.Time) time.Time {
	if l.EarnedUntil.After(now) {
		return l.EarnedUntil
	}
	return now
}

// Admission decides whether a new ticket may be issued: one more full
// credit must fit the daily limit and the bank, counting open tickets.
func (p AdRewardPolicy) Admission(l AdLedger, now time.Time) AdReason {
	if l.CreditedToday >= p.DailyLimit {
		return AdDailyLimit
	}
	if l.OpenTickets >= AdMaxOpenTickets || l.IssuedLastHour >= AdHourlyTickets || l.CreditedToday+l.OpenTickets >= p.DailyLimit {
		return AdBusy
	}
	if l.start(now).Add(time.Duration(l.OpenTickets+1) * p.reward()).After(now.Add(p.bank())) {
		return AdBankFull
	}
	return AdOK
}

// Credit decides the credit of one verified ad: the new ad-earned end and
// whole minutes credited, cut to the bank, or a refusal reason.
func (p AdRewardPolicy) Credit(l AdLedger, now time.Time) (time.Time, int, AdReason) {
	if l.CreditedToday >= p.DailyLimit {
		return time.Time{}, 0, AdDailyLimit
	}
	start := l.start(now)
	room := now.Add(p.bank()).Sub(start)
	minutes := int(min(p.reward(), room) / time.Minute)
	if minutes < 1 {
		return time.Time{}, 0, AdBankFull
	}
	return start.Add(time.Duration(minutes) * time.Minute), minutes, AdOK
}

// AdOffer is the wire view of B-BR-ADS-07 (POST /v1/premium/ad-rewards/offer).
type AdOffer struct {
	IOSAdUnit     string        `json:"ios_ad_unit,omitempty"`
	Enabled       bool          `json:"enabled"`
	MinutesPerAd  int           `json:"minutes_per_ad"`
	DailyLimit    int           `json:"daily_limit"`
	CreditedToday int           `json:"credited_today"`
	OpenTickets   int           `json:"open_tickets"`
	CanRequest    bool          `json:"can_request"`
	Reason        AdReason      `json:"reason"`
	EarnedUntil   *time.Time    `json:"earned_until"`
	DayResetsAt   time.Time     `json:"day_resets_at"`
	Ticket        *AdTicketView `json:"ticket"`
}

// Offer builds the offer of one account; a channel that is off offers nothing.
func (p AdRewardPolicy) Offer(l AdLedger, now time.Time, enabled bool) AdOffer {
	_, reset := AdDay(now)
	offer := AdOffer{
		Enabled: enabled, MinutesPerAd: p.RewardMinutes, DailyLimit: p.DailyLimit,
		CreditedToday: l.CreditedToday, OpenTickets: l.OpenTickets, Reason: AdOff, DayResetsAt: reset,
	}
	if l.EarnedUntil.After(now) {
		until := l.EarnedUntil.UTC()
		offer.EarnedUntil = &until
	}
	if enabled {
		offer.Reason = p.Admission(l, now)
		offer.CanRequest = offer.Reason == AdOK
	}
	return offer
}

// Stored ticket states; "expired" is derived from an open ticket's end.
const (
	AdTicketOpen     = "open"
	AdTicketCredited = "credited"
	AdTicketRefused  = "refused"
)

// AdTicketRecord is one stored ticket.
type AdTicketRecord struct {
	ID, AccountID   string
	State           string
	ExpiresAt       time.Time
	CreditedMinutes int
}

// AdTicketView is the owner's view of a ticket.
type AdTicketView struct {
	TicketID        string `json:"ticket_id"`
	State           string `json:"state"`
	CreditedMinutes int    `json:"credited_minutes"`
}

// View reports the ticket; an open ticket expires at ExpiresAt, exclusive.
func (r AdTicketRecord) View(now time.Time) AdTicketView {
	view := AdTicketView{TicketID: r.ID, State: r.State}
	switch {
	case r.State == AdTicketCredited:
		view.CreditedMinutes = r.CreditedMinutes
	case r.State == AdTicketOpen && !now.Before(r.ExpiresAt):
		view.State = "expired"
	case r.State != AdTicketOpen:
		view.State = AdTicketRefused
	}
	return view
}

// AdTransactionDigest keys an AdMob transaction ID; the ID itself is never
// stored (B-BR-ADS-10).
func AdTransactionDigest(transactionID string) string {
	sum := sha256.Sum256([]byte("admob-ssv\x00" + transactionID))
	return hex.EncodeToString(sum[:])
}

// mergeAds adds the ad-earned source (B-BR-ADS-06) before admin grants,
// so an open-ended admin grant still reports no end.
func mergeAds(result Status, s *Snapshot, now time.Time) Status {
	return mergeEarned(result, s.AdValidUntil, now, SourceAds, "verified-ads")
}

// mergeEarned adds Premium time that the server itself verified, as one more
// source of the same PRO bundle.
func mergeEarned(result Status, end, now time.Time, source, reason string) Status {
	if end.IsZero() || !now.Before(end) {
		return result
	}
	hadAny := len(result.Capabilities) > 0
	seen := make(map[string]bool, len(result.Capabilities))
	for _, capability := range result.Capabilities {
		seen[capability] = true
	}
	for _, capability := range PremiumCapabilities() {
		if !seen[capability] {
			result.Capabilities = append(result.Capabilities, capability)
			seen[capability] = true
		}
	}
	result.State = Active
	if !hadAny {
		result.Reason = reason
	}
	until := end.UTC()
	if result.ValidUntil == nil || until.After(*result.ValidUntil) {
		result.ValidUntil = &until
	}
	result.Tiers = append(result.Tiers, TierStatus{Tier: "PRO", Source: source, ValidUntil: &until})
	return result
}
