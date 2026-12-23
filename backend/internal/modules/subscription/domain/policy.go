// Package domain owns Premium rights independently of community trust.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

type State string

const (
	None              State = "NONE"
	Pending           State = "PENDING"
	Active            State = "ACTIVE"
	Canceled          State = "CANCELED"
	Grace             State = "GRACE"
	Hold              State = "HOLD"
	Paused            State = "PAUSED"
	Expired           State = "EXPIRED"
	Revoked           State = "REVOKED"
	Unknown           State = "UNKNOWN"
	ProofFreshness          = 15 * time.Minute
	VerificationLease       = 20 * time.Second
	ProviderTimeout         = 5 * time.Second
	MaxTokenBytes           = 4096

	// AcknowledgementWindow is how long Google Play waits for the server
	// before it refunds an unacknowledged subscription (B-BR-STORE-08).
	AcknowledgementWindow = 72 * time.Hour
	// AcknowledgementAttempts spends AcknowledgementRetryDelay past that window.
	AcknowledgementAttempts = 80
)

// AcknowledgementRetryDelay doubles from one minute up to one hour, so a short
// failure recovers quickly and a long outage keeps trying. Attempts start at 1.
func AcknowledgementRetryDelay(attempt int32) time.Duration {
	delay := time.Minute
	for ; attempt > 1 && delay < time.Hour; attempt-- {
		delay *= 2
	}
	return min(delay, time.Hour)
}

var (
	ErrInvalid      = errors.New("subscription: invalid input")
	ErrUnauthorized = errors.New("subscription: authentication required")
	ErrConflict     = errors.New("subscription: operation conflict")
	ErrBusy         = errors.New("subscription: verification busy")
	ErrUnavailable  = errors.New("subscription: provider unavailable")
	ErrDenied       = errors.New("subscription: proof denied")
	ErrStale        = errors.New("subscription: stale verification")
	ErrNotFound     = errors.New("subscription: purchase unavailable")
	ErrQuota        = errors.New("subscription: admission exhausted")
	// ErrCoinBank refuses coin time past its limit (B-BR-COIN-16).
	ErrCoinBank = errors.New("subscription: coin time bank full")
)

// Store providers that issue in-app purchases (B-BR-STORE-01).
const (
	ProviderPlay     = "play"
	ProviderAppStore = "app_store"
)

// ValidProvider reports whether provider names a supported store.
func ValidProvider(provider string) bool {
	return provider == ProviderPlay || provider == ProviderAppStore
}

type Snapshot struct {
	// Provider is the store that issued the purchase; empty means Play.
	Provider     string
	State        State
	ValidUntil   time.Time
	VerifiedAt   time.Time
	ProductID    string
	BasePlanID   string
	Retired      bool
	Acknowledged bool

	// WebCapabilities/WebValidUntil are projected from verified web payment
	// grants; they are independent of Play proof and credentials.
	WebCapabilities []string
	WebValidUntil   time.Time
	// AdminCapabilities/AdminValidUntil are projected from admin grants.
	AdminCapabilities []string
	AdminValidUntil   time.Time
	// AdValidUntil is the ad-earned end (B-BR-ADS-06); zero when none.
	AdValidUntil time.Time
	// CoinValidUntil is the coin-earned end (B-BR-COIN-16); zero when none.
	CoinValidUntil time.Time
	// Tiers carries admin grant tier metadata (source "admin").
	Tiers []TierStatus
}

// TierStatus is one additive entitlement source reported by the status read.
type TierStatus struct {
	Tier       string     `json:"tier"`
	Source     string     `json:"source"`
	ValidUntil *time.Time `json:"valid_until"`
}

type Status struct {
	PolicyVersion      int          `json:"policy_version"`
	State              State        `json:"state"`
	Reason             string       `json:"reason"`
	Capabilities       []string     `json:"capabilities"`
	ValidUntil         *time.Time   `json:"valid_until"`
	RetainedDataAccess bool         `json:"retained_data_access"`
	PaymentsConfigured bool         `json:"payments_configured"`
	Tiers              []TierStatus `json:"tiers"`
}

// PremiumCapabilities is the frozen PRO bundle shared by paid Premium and
// admin-granted PRO.
func PremiumCapabilities() []string {
	return []string{"cloud.sync", "cloud.backup", "cloud.restore", "alerts.advanced", "professional.write", "professional.report", "vehicles.multiple"}
}

func Evaluate(s *Snapshot, now time.Time, live bool) Status {
	result := Status{PolicyVersion: 1, State: None, Reason: "no-purchase", Capabilities: []string{}, RetainedDataAccess: true, Tiers: []TierStatus{}}
	if !live {
		result.Reason = "account-inactive"
		return result
	}
	if s == nil {
		return result
	}
	result.State = s.State
	if !ValidState(s.State) {
		result.State = Unknown
	}
	if !s.ValidUntil.IsZero() {
		until := s.ValidUntil.UTC()
		result.ValidUntil = &until
	}
	if s.Retired {
		result.Reason = "purchase-retired"
		return mergeAdmin(mergeCoins(mergeAds(mergeWeb(result, s, now), s, now), s, now), s, now)
	}
	if s.VerifiedAt.IsZero() || now.Before(s.VerifiedAt) || now.Sub(s.VerifiedAt) >= ProofFreshness {
		result.Reason = "proof-stale"
		return mergeAdmin(mergeCoins(mergeAds(mergeWeb(result, s, now), s, now), s, now), s, now)
	}
	if !now.Before(s.ValidUntil) {
		result.Reason = "access-expired"
		return mergeAdmin(mergeCoins(mergeAds(mergeWeb(result, s, now), s, now), s, now), s, now)
	}
	switch s.State {
	case Active, Canceled, Grace:
		result.Reason = "verified"
		result.Capabilities = PremiumCapabilities()
		until := s.ValidUntil.UTC()
		source := s.Provider
		if source == "" {
			source = ProviderPlay
		}
		result.Tiers = append(result.Tiers, TierStatus{Tier: "PRO", Source: source, ValidUntil: &until})
	default:
		result.Reason = "state-ineligible"
	}
	return mergeAdmin(mergeCoins(mergeAds(mergeWeb(result, s, now), s, now), s, now), s, now)
}

// laterEnd is the end of the merged access. Only a source that gives access
// has a say: without one, current is the date of a purchase that was refunded,
// is on hold or lost its proof, and a client would keep Premium until then.
func laterEnd(current *time.Time, until time.Time, active bool) *time.Time {
	if active && current != nil && !until.After(*current) {
		return current
	}
	return &until
}

func mergeWeb(result Status, s *Snapshot, now time.Time) Status {
	if len(s.WebCapabilities) == 0 || s.WebValidUntil.IsZero() || !now.Before(s.WebValidUntil) {
		return result
	}
	hadPlay := len(result.Capabilities) > 0
	seen := make(map[string]bool, len(result.Capabilities)+len(s.WebCapabilities))
	for _, capability := range result.Capabilities {
		seen[capability] = true
	}
	for _, capability := range s.WebCapabilities {
		if !seen[capability] {
			result.Capabilities = append(result.Capabilities, capability)
			seen[capability] = true
		}
	}
	result.State = Active
	if hadPlay {
		result.Reason = "verified"
	} else {
		result.Reason = "verified-web"
	}
	until := s.WebValidUntil.UTC()
	result.ValidUntil = laterEnd(result.ValidUntil, until, hadPlay)
	result.Tiers = append(result.Tiers, TierStatus{Tier: "PRO", Source: "web", ValidUntil: &until})
	return result
}

func mergeAdmin(result Status, s *Snapshot, now time.Time) Status {
	if len(s.AdminCapabilities) == 0 {
		return result
	}
	// An admin tier without valid_until is open-ended (until revoked).
	unbounded := false
	for _, tier := range s.Tiers {
		unbounded = unbounded || (tier.Source == "admin" && tier.ValidUntil == nil)
	}
	if !unbounded && !s.AdminValidUntil.IsZero() && !now.Before(s.AdminValidUntil) {
		return result
	}
	hadAny := len(result.Capabilities) > 0
	seen := make(map[string]bool, len(result.Capabilities)+len(s.AdminCapabilities))
	for _, capability := range result.Capabilities {
		seen[capability] = true
	}
	for _, capability := range s.AdminCapabilities {
		if !seen[capability] {
			result.Capabilities = append(result.Capabilities, capability)
			seen[capability] = true
		}
	}
	result.State = Active
	if !hadAny {
		result.Reason = "verified-admin"
	}
	if unbounded {
		result.ValidUntil = nil
	} else if !s.AdminValidUntil.IsZero() {
		result.ValidUntil = laterEnd(result.ValidUntil, s.AdminValidUntil.UTC(), hadAny)
	}
	result.Tiers = append(result.Tiers, s.Tiers...)
	return result
}

func ValidState(s State) bool {
	switch s {
	case None, Pending, Active, Canceled, Grace, Hold, Paused, Expired, Revoked, Unknown:
		return true
	}
	return false
}
func ValidID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	return err == nil
}
func ValidToken(s string) bool {
	if len(s) == 0 || len(s) > MaxTokenBytes {
		return false
	}
	for _, c := range s {
		if c <= 32 || c > 126 {
			return false
		}
	}
	return true
}
func TokenDigest(environment, packageName, token string) string {
	return StoreTokenDigest(ProviderPlay, environment, packageName, token)
}

// StoreTokenDigest keys a purchase by store, environment, app identity and
// the store's stable purchase key (B-BR-STORE-05). The Play form is the
// frozen PRM01 digest, so rows written before App Store support keep their
// keys. An unknown provider yields an empty digest, which no store accepts.
func StoreTokenDigest(provider, environment, appID, token string) string {
	if !ValidProvider(provider) {
		return ""
	}
	sum := sha256.Sum256([]byte(provider + "\x00" + environment + "\x00" + appID + "\x00" + token))
	return hex.EncodeToString(sum[:])
}
