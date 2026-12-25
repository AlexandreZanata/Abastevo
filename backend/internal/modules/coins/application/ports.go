// Package application runs the use cases of Abastevo Coins
// (docs/product/community/coins.md). Every command of a driver is authorized
// again inside its own transaction; the decision of the team and the visit of
// a validated price join the transaction of their caller.
package application

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// Principal is a live account session and, for a signed command, the device
// signature that the transport verified.
type Principal struct{ AccountID, FamilyID, ContributorID, KeyID string }

func (p Principal) session() bool { return domain.ValidID(p.AccountID) && domain.ValidID(p.FamilyID) }
func (p Principal) signed() bool {
	return p.session() && domain.ValidID(p.ContributorID) && domain.ValidID(p.KeyID)
}

// Premium is the port of the subscription module (B-BR-COIN-16). Each method
// joins the caller's transaction, which already holds the account row lock.
type Premium interface {
	// OtherPremiumActive reports Premium of a store, the web, the team or ads.
	OtherPremiumActive(ctx context.Context, tx pgx.Tx, accountID string, now time.Time) (bool, error)
	// CoinValidUntil is the coin-earned end, zero when there is none.
	CoinValidUntil(ctx context.Context, tx pgx.Tx, accountID string) (time.Time, error)
	// ExtendCoinTime adds duration, at most bank ahead of now.
	ExtendCoinTime(ctx context.Context, tx pgx.Tx, accountID string, duration, bank time.Duration, now time.Time) (time.Time, error)
}

// Membership is the owner's view of joining, leaving and settings.
type Membership struct {
	Joined        bool       `json:"joined"`
	JoinedAt      *time.Time `json:"joined_at"`
	TermsVersion  string     `json:"terms_version"`
	ShowGuardian  bool       `json:"show_guardian"`
	Suspended     bool       `json:"suspended"`
	SuspendedTill *time.Time `json:"suspended_until"`
}

// Limits is the use of the current coin day and week (B-BR-COIN-09).
type Limits struct {
	DayVisits    int       `json:"day_visits"`
	DayLimit     int       `json:"day_limit"`
	DayResetsAt  time.Time `json:"day_resets_at"`
	WeekCoins    int       `json:"week_coins"`
	WeekLimit    int       `json:"week_limit"`
	WeekResetsAt time.Time `json:"week_resets_at"`
	// DayVisitsLeft and WeekCoinsLeft are what still pays, never negative.
	DayVisitsLeft int `json:"day_visits_left"`
	WeekCoinsLeft int `json:"week_coins_left"`
}

// FirstExchange is the progress of B-BR-COIN-15.
type FirstExchange struct {
	Ready          bool      `json:"ready"`
	AccountReadyAt time.Time `json:"account_ready_at"`
	Visits         int       `json:"visits"`
	VisitsNeeded   int       `json:"visits_needed"`
	Days           int       `json:"days"`
	DaysNeeded     int       `json:"days_needed"`
}

// OfferView is one exchange and whether it may happen now.
type OfferView struct {
	domain.Offer
	Available bool                  `json:"available"`
	Reason    domain.ExchangeReason `json:"reason"`
}

// VisitView is the owner's view of one visit. Station fields are empty after
// the visit forgot where it was made (B-BR-COIN-20). InReview tells only that
// a person will look; the flags stay with the team, so that the sample cannot
// be recognized.
type VisitView struct {
	ID          string        `json:"id"`
	StationID   string        `json:"station_id,omitempty"`
	StationName string        `json:"station_name,omitempty"`
	ReceivedAt  time.Time     `json:"received_at"`
	State       domain.State  `json:"state"`
	Coins       int           `json:"coins"`
	Reason      domain.Reason `json:"reason,omitempty"`
	InReview    bool          `json:"in_review"`
	ReleaseAt   *time.Time    `json:"release_at"`
	ClosedAt    *time.Time    `json:"closed_at"`
}

// Wallet is the owner's whole program state.
type Wallet struct {
	Enabled       bool          `json:"enabled"`
	Policy        string        `json:"policy"`
	TermsVersion  string        `json:"current_terms_version"`
	Membership    Membership    `json:"membership"`
	Balance       int           `json:"balance"`
	PendingCoins  int           `json:"pending_coins"`
	PendingVisits int           `json:"pending_visits"`
	Limits        Limits        `json:"limits"`
	FirstExchange FirstExchange `json:"first_exchange"`
	Offers        []OfferView   `json:"offers"`
	PremiumUntil  *time.Time    `json:"premium_until"`
	Visits        []VisitView   `json:"visits"`
	// OwnStationIDs are the stations that the account represents, where a
	// visit earns nothing (B-BR-COIN-07).
	OwnStationIDs []string `json:"own_station_ids"`
}

// LedgerEntry is one immutable change of the balance (B-BR-COIN-14).
// Sequence counts the entries of the account and is the cursor.
type LedgerEntry struct {
	Sequence     int64      `json:"sequence"`
	Kind         string     `json:"kind"`
	Coins        int        `json:"coins"`
	Balance      int        `json:"balance_after"`
	VisitID      string     `json:"visit_id,omitempty"`
	Offer        string     `json:"offer,omitempty"`
	PremiumUntil *time.Time `json:"premium_until,omitempty"`
	At           time.Time  `json:"at"`
}

// Kinds of a ledger entry.
const (
	KindEarn     = "EARN"
	KindRedeem   = "REDEEM"
	KindReversal = "REVERSAL"
)

// VisitCursor continues a visit page after the last visit of the previous
// one; the zero value starts with the newest.
type VisitCursor struct {
	At time.Time
	ID string
}

// Redemption is the result of an exchange. A repeated operation returns the
// first one with Replayed set.
type Redemption struct {
	OperationID  string       `json:"operation_id"`
	Offer        domain.Offer `json:"offer"`
	Balance      int          `json:"balance"`
	PremiumUntil time.Time    `json:"premium_until"`
	At           time.Time    `json:"redeemed_at"`
	Replayed     bool         `json:"-"`
}

// ExchangeRefusal is an exchange that B-BR-COIN-15 or -16 does not allow now.
type ExchangeRefusal struct{ Reason domain.ExchangeReason }

func (e *ExchangeRefusal) Error() string { return "coins: exchange refused: " + string(e.Reason) }

// Action is a decision of the team about one visit (B-BR-COIN-13).
type Action string

const (
	Approve Action = "APPROVE"
	Reject  Action = "REJECT"
	Fraud   Action = "FRAUD"
)

// Decision is one audited decision of the team.
type Decision struct {
	VisitID string
	Action  Action
	// Reviewer names who decided for the record, such as "owner" or
	// "member:<uuid>".
	Reviewer string
	// ReviewerAccountID is the app account linked to that person, if any.
	// Nobody decides a visit of their own account.
	ReviewerAccountID string
	// SuspendDays applies to FRAUD: whole days, or 0 for no end.
	SuspendDays int
}

// DecisionResult is what changed, for the audit of the caller.
type DecisionResult struct {
	AccountID      string
	ClosedVisits   int
	ReversedCoins  int
	SuspendedUntil *time.Time
	Suspended      bool
}

// SuspensionChange suspends an account or lifts its suspension.
type SuspensionChange struct {
	AccountID         string
	ReviewerAccountID string
	Lift              bool
	// Days is the whole number of days, or 0 for no end.
	Days int
}

// MaxSuspensionDays bounds a suspension that has an end.
const MaxSuspensionDays = 3650

// Store persists the program. Every method that takes a transaction leaves
// commit and rollback to its caller.
type Store interface {
	Wallet(ctx context.Context, p Principal, now time.Time, enabled bool) (Wallet, error)
	LedgerPage(ctx context.Context, p Principal, before int64, limit int) ([]LedgerEntry, error)
	VisitPage(ctx context.Context, p Principal, after VisitCursor, limit int) ([]VisitView, error)
	Join(ctx context.Context, p Principal, installationDigest, termsVersion string, now time.Time) (Membership, error)
	Leave(ctx context.Context, p Principal, now time.Time) (Membership, error)
	SetGuardian(ctx context.Context, p Principal, show bool, now time.Time) (Membership, error)
	Redeem(ctx context.Context, p Principal, operationID string, offer domain.Offer, now time.Time) (Redemption, error)

	RecordValidated(ctx context.Context, tx pgx.Tx, observationID, visitID string, now time.Time) (bool, error)
	Decide(ctx context.Context, tx pgx.Tx, d Decision, now time.Time) (DecisionResult, error)
	SetSuspension(ctx context.Context, tx pgx.Tx, c SuspensionChange, now time.Time) error

	Settle(ctx context.Context, now time.Time, batch int, sampled func() bool) (int, error)
	Release(ctx context.Context, now time.Time, batch int) (ReleaseResult, error)
	Forget(ctx context.Context, now time.Time, batch int) (int, error)

	// Joined reports whether the contributor belongs to an active account
	// that is in the program now.
	Joined(ctx context.Context, contributorID string) (bool, error)
	// AccountData reads the program data of a contributor's account for its
	// data export; nil when there is none.
	AccountData(ctx context.Context, contributorID string, now time.Time) (*AccountData, error)
}

// Position is the phone's fix of one receipt. It lives only for the call.
type Position struct {
	domain.Fix
	Latitude, Longitude float64
}

// ReleaseResult counts what one release pass did.
type ReleaseResult struct{ Credited, Closed, ReviewsEnded int }
