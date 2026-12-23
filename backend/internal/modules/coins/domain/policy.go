// Package domain owns the rules of Abastevo Coins
// (docs/product/community/coins.md, B-BR-COIN-01..20). It decides every
// amount, limit and release from facts and the server clock. Coins never feed
// trust, validation, consensus, moderation or a ranking (B-BR-COIN-18).
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // The coin day must not depend on the host's zone files.
)

// PolicyVersion names the frozen rule set below.
const PolicyVersion = "coins-v1"

// CurrentTermsVersion names the program terms that a driver accepts by
// joining (B-BR-COIN-01). A new text of the terms needs a new value here.
const CurrentTermsVersion = "coins-terms-v1"

// Amounts of the policy (table of the product document).
const (
	CoinsStaleStation = 20
	CoinsNewPrice     = 10
	CoinsConfirmation = 5
)

// Time windows of the policy.
const (
	// StationStaleAfter: a station without a community price for this long
	// pays the first line of the table.
	StationStaleAfter = 7 * 24 * time.Hour
	// FuelStaleAfter: a price older than this is worth sending again, and a
	// confirmation needs a price at most this old.
	FuelStaleAfter = 24 * time.Hour
	// SettleDelay lets the other fuels of the board arrive (B-BR-COIN-08).
	SettleDelay = 10 * time.Minute
	// ReleaseDelay keeps the coins pending (B-BR-COIN-12).
	ReleaseDelay = 48 * time.Hour
	// PhotoCleanupMargin: the evidence module starts to delete a photo this
	// long before its 24 hours end, and the review ends then (B-BR-COIN-11).
	PhotoCleanupMargin = 2 * time.Hour
	// PhotoReviewWindow is the photo time that a driver leaves to the team. A
	// visit that arrives with less earns nothing without a decision.
	PhotoReviewWindow = 12 * time.Hour
	// Retention: later a visit forgets its station and receipt (B-BR-COIN-20).
	Retention = 90 * 24 * time.Hour
)

// Limits of B-BR-COIN-09 and reviews of B-BR-COIN-05 and -10.
const (
	DailyVisits        = 3
	DailyStationVisits = 1
	WeekStationVisits  = 2
	WeeklyCoins        = 100
	ReviewedVisits     = 5
	SampleOneIn        = 10
	SimilarPhotoBits   = 4
)

// Exchange of B-BR-COIN-15 and -16.
const (
	OfferWeek             = "premium-7d"
	OfferWeekCoins        = 100
	OfferWeekDays         = 7
	FirstExchangeAge      = 14 * 24 * time.Hour
	FirstExchangeVisits   = 5
	FirstExchangeDays     = 3
	PremiumBank           = 31 * 24 * time.Hour
	DayZone               = "America/Sao_Paulo"
	installationNamespace = "abastevo-coins-installation\x00"
)

// Errors of the program; a transport maps each to one stable code.
var (
	ErrInvalid        = errors.New("coins: invalid input")
	ErrUnauthorized   = errors.New("coins: authentication required")
	ErrUnavailable    = errors.New("coins: unavailable")
	ErrOff            = errors.New("coins: program is off")
	ErrDeviceInUse    = errors.New("coins: installation belongs to another account")
	ErrTermsOutdated  = errors.New("coins: terms version is not current")
	ErrNotJoined      = errors.New("coins: account has not joined")
	ErrConflict       = errors.New("coins: operation conflict")
	ErrNotFound       = errors.New("coins: not found")
	ErrVisitClosed    = errors.New("coins: visit is not open for a decision")
	ErrOwnVisit       = errors.New("coins: nobody decides their own account")
	ErrReviewNotReady = errors.New("coins: visit has no review waiting for approval")
)

var zone = func() *time.Location {
	loc, err := time.LoadLocation(DayZone)
	if err != nil {
		panic("coins: embedded zone " + DayZone + " unavailable")
	}
	return loc
}()

// CoinDay returns the Brasília calendar day of at, as a UTC midnight date for
// storage, and the UTC instant the next day starts.
func CoinDay(at time.Time) (day, next time.Time) {
	y, m, d := at.In(zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), time.Date(y, m, d+1, 0, 0, 0, 0, zone).UTC()
}

// CoinWeek returns the Monday of the Brasília week of at, as a UTC midnight
// date for storage, and the UTC instant the next week starts.
func CoinWeek(at time.Time) (monday, next time.Time) {
	local := at.In(zone)
	y, m, d := local.Date()
	d -= (int(local.Weekday()) + 6) % 7
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), time.Date(y, m, d+7, 0, 0, 0, 0, zone).UTC()
}

// WeekBounds returns the instants at which the coin week of at starts and ends.
func WeekBounds(at time.Time) (start, end time.Time) {
	_, end = CoinWeek(at)
	_, start = CoinWeek(at.Add(-7 * 24 * time.Hour))
	return start, end
}

// ValidID reports whether s is a canonical lower-case UUID.
func ValidID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	return err == nil
}

// InstallationDigest keys an installation. The identifier itself is never
// stored (B-BR-COIN-02). It is empty for anything but a non-nil UUID.
func InstallationDigest(installationID string) string {
	if !ValidID(installationID) || installationID == "00000000-0000-0000-0000-000000000000" {
		return ""
	}
	sum := sha256.Sum256([]byte(installationNamespace + installationID))
	return hex.EncodeToString(sum[:])
}

var termsVersion = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,63}$`)

// ValidTermsVersion bounds the recorded terms version (B-BR-COIN-01).
func ValidTermsVersion(version string) bool { return termsVersion.MatchString(version) }

// Suspension is the last suspension of one account; the zero value is none. A
// lifted one keeps its interval, because it still covers what was made in it.
type Suspension struct {
	From time.Time
	// Until is zero for a suspension without an end.
	Until  time.Time
	Reason string
}

// Reasons of a suspension.
const (
	SuspendedForFraud = "fraud"
	SuspendedByTeam   = "team"
)

// Covers reports whether something made at the instant was made during the
// suspension.
func (s Suspension) Covers(at time.Time) bool {
	return !s.From.IsZero() && !at.Before(s.From) && (s.Until.IsZero() || at.Before(s.Until))
}

// InForce reports whether the suspension stops a command now. A suspension
// never starts in the future: one that seems to was stored while the command
// waited for the account, or by a host whose clock is ahead, and it counts.
func (s Suspension) InForce(now time.Time) bool {
	return !s.From.IsZero() && (s.Until.IsZero() || now.Before(s.Until))
}

// Replacing is the suspension that takes the place of the previous one. When
// that one is still in force the start stays, so no moment is left out.
func (s Suspension) Replacing(previous Suspension, now time.Time) Suspension {
	if previous.InForce(now) && previous.From.Before(s.From) {
		s.From = previous.From
	}
	return s
}

// Longest is Replacing, but keeps the suspension that ends later, so that
// marking fraud never shortens a suspension already in force.
func (s Suspension) Longest(other Suspension, now time.Time) Suspension {
	switch {
	case !other.InForce(now):
		return s
	case other.Until.IsZero() && !s.Until.IsZero(), !s.Until.IsZero() && other.Until.After(s.Until):
		return other
	default:
		return s.Replacing(other, now)
	}
}

// Lifted ends the suspension now. One that already ended does not change, and
// one that covered no moment leaves nothing.
func (s Suspension) Lifted(now time.Time) Suspension {
	now = now.Truncate(time.Microsecond) // what PostgreSQL keeps
	switch {
	case !s.InForce(now):
		return s
	case !now.After(s.From):
		return Suspension{}
	default:
		s.Until = now
		return s
	}
}
