package application

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
)

// Errors of an AdMob server-side verification (SSV) callback.
var (
	ErrAdSignature = errors.New("subscription: ad callback signature invalid")
	ErrAdMalformed = errors.New("subscription: ad callback malformed")
	ErrAdKeys      = errors.New("subscription: ad verifier keys unavailable")
)

// AdCallback is a callback whose signature verified (B-BR-ADS-02).
type AdCallback struct {
	AdUnit        string
	CustomData    string
	TransactionID string
}

// AdVerifier checks the signature of a raw SSV callback query string.
type AdVerifier interface {
	Verify(ctx context.Context, rawQuery string) (AdCallback, error)
}

// Outcomes of a verified callback; every one answers 200 (B-BR-ADS-05).
const (
	AdOutcomeCredited        = "credited"
	AdOutcomeDuplicate       = "duplicate"
	AdOutcomeTicketUsed      = "ticket-used"
	AdOutcomeUnknownTicket   = "unknown-ticket"
	AdOutcomeExpired         = "expired"
	AdOutcomeAccountInactive = "account-inactive"
	AdOutcomeNoTicket        = "no-ticket"
	AdOutcomeWrongUnit       = "wrong-unit"
)

// AdTicketIssue is a ticket for one ad and the offer after issuing it.
type AdTicketIssue struct {
	TicketID  string         `json:"ticket_id"`
	ExpiresAt time.Time      `json:"expires_at"`
	Offer     domain.AdOffer `json:"offer"`
	Replayed  bool           `json:"-"`
}

// AdRefusal is a ticket refused by a limit of B-BR-ADS-03/04.
type AdRefusal struct {
	Reason  domain.AdReason
	RetryAt time.Time
}

func (e *AdRefusal) Error() string { return "subscription: ad ticket refused: " + string(e.Reason) }

// Is lets callers treat every refusal as an exhausted quota.
func (e *AdRefusal) Is(target error) bool { return target == domain.ErrQuota }

// AdRewardStore persists tickets, credits and balances.
type AdRewardStore interface {
	AdOffer(ctx context.Context, p Principal, ticketID string, policy domain.AdRewardPolicy, now time.Time, enabled bool) (domain.AdOffer, error)
	IssueAdTicket(ctx context.Context, p Principal, operationID, ticketID string, policy domain.AdRewardPolicy, now time.Time) (AdTicketIssue, error)
	CreditAdTicket(ctx context.Context, ticketID, transactionDigest string, policy domain.AdRewardPolicy, now time.Time) (string, error)
}

var adUnitPattern = regexp.MustCompile(`^ca-app-pub-[0-9]{16}/[0-9]{10}$`)

// ValidAdUnit reports whether unit is an AdMob ad unit ID.
func ValidAdUnit(unit string) bool { return adUnitPattern.MatchString(unit) }

// AdRewards earns Premium time from verified rewarded ads (B-BR-ADS-01..11).
type AdRewards struct {
	Store    AdRewardStore
	Verifier AdVerifier
	Policy   domain.AdRewardPolicy
	// AdUnit is the configured rewarded ad unit, ca-app-pub-…/…; empty is off.
	AdUnit    string
	IOSAdUnit string
	Clock     func() time.Time
	NewID     func() string
}

// Configured reports whether tickets and callbacks may run (B-BR-ADS-11).
func (a *AdRewards) Configured() bool {
	return a != nil && a.Store != nil && a.Verifier != nil && a.Policy.Valid() && ValidAdUnit(a.AdUnit)
}

func (a *AdRewards) iosUnit() string {
	publisher, _, _ := strings.Cut(a.AdUnit, "/")
	if !a.Configured() || !ValidAdUnit(a.IOSAdUnit) || !strings.HasPrefix(a.IOSAdUnit, publisher+"/") || a.IOSAdUnit == a.AdUnit {
		return ""
	}
	return a.IOSAdUnit
}

func (a *AdRewards) now() time.Time {
	if a.Clock != nil {
		return a.Clock().UTC()
	}
	return time.Now().UTC()
}

// Offer reads the owner's offer, and the state of one of the owner's own
// tickets when ticketID is set.
func (a *AdRewards) Offer(ctx context.Context, p Principal, ticketID string) (domain.AdOffer, error) {
	if !domain.ValidID(p.AccountID) || !domain.ValidID(p.FamilyID) {
		return domain.AdOffer{}, domain.ErrUnauthorized
	}
	if ticketID != "" && !domain.ValidID(ticketID) {
		return domain.AdOffer{}, domain.ErrInvalid
	}
	if a == nil || a.Store == nil {
		return domain.AdOffer{}, domain.ErrUnavailable
	}
	policy := a.Policy
	if !policy.Valid() {
		policy = domain.DefaultAdRewardPolicy()
	}
	offer, err := a.Store.AdOffer(ctx, p, ticketID, policy, a.now(), a.Configured())
	if err == nil && offer.Enabled {
		offer.IOSAdUnit = a.iosUnit()
	}
	return offer, err
}

// IssueTicket issues a ticket for one ad to a signed owner. A retry with the
// same operation ID returns the same ticket.
func (a *AdRewards) IssueTicket(ctx context.Context, p Principal, operationID string) (AdTicketIssue, error) {
	if !a.Configured() {
		return AdTicketIssue{}, domain.ErrUnavailable
	}
	if !domain.ValidID(p.AccountID) || !domain.ValidID(p.FamilyID) || !domain.ValidID(p.ContributorID) || !domain.ValidID(p.KeyID) {
		return AdTicketIssue{}, domain.ErrUnauthorized
	}
	if !domain.ValidID(operationID) {
		return AdTicketIssue{}, domain.ErrInvalid
	}
	if a.NewID == nil {
		return AdTicketIssue{}, domain.ErrUnavailable
	}
	ticketID := a.NewID()
	if !domain.ValidID(ticketID) {
		return AdTicketIssue{}, domain.ErrUnavailable
	}
	issue, err := a.Store.IssueAdTicket(ctx, p, operationID, ticketID, a.Policy, a.now())
	if err == nil && issue.Offer.Enabled {
		issue.Offer.IOSAdUnit = a.iosUnit()
	}
	return issue, err
}

// Callback verifies and applies one SSV callback. It returns the outcome of
// a verified callback, or ErrInvalid (bad signature or shape) or
// ErrUnavailable (off, keys or store unavailable).
func (a *AdRewards) Callback(ctx context.Context, rawQuery string) (string, error) {
	if !a.Configured() {
		return "", domain.ErrUnavailable
	}
	callback, err := a.Verifier.Verify(ctx, rawQuery)
	switch {
	case errors.Is(err, ErrAdKeys):
		return "", domain.ErrUnavailable
	case err != nil:
		return "", domain.ErrInvalid
	}
	// The callback names the unit by its number, without the publisher.
	_, unit, _ := strings.Cut(a.AdUnit, "/")
	_, iosUnit, _ := strings.Cut(a.iosUnit(), "/")
	if callback.AdUnit != unit && (iosUnit == "" || callback.AdUnit != iosUnit) {
		return AdOutcomeWrongUnit, nil
	}
	if !domain.ValidID(callback.CustomData) || callback.TransactionID == "" {
		return AdOutcomeNoTicket, nil
	}
	return a.Store.CreditAdTicket(ctx, callback.CustomData, domain.AdTransactionDigest(callback.TransactionID), a.Policy, a.now())
}
