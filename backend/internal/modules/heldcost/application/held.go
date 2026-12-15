// Package application owns the company decision over fuelings and direct
// expenses held by the signed intake (B-BR-EMP-637, BUC-EMP-348, EDR-401).
package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"time"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	fueling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
)

var (
	ErrUnavailable     = errors.New("held cost unavailable")
	ErrNotFound        = errors.New("held cost not found")
	ErrUnauthorized    = errors.New("held cost reviewer unauthorized")
	ErrOperationReused = errors.New("held cost operation identifier reused")
)

type private struct{}

func (private) String() string                 { return "EnterpriseHeldCost(redacted)" }
func (p private) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, p.String()) }
func (p private) LogValue() slog.Value         { return slog.StringValue(p.String()) }
func (p private) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

func canonicalID(raw string) bool {
	v, err := kernel.ParseOrgID(raw)
	return err == nil && v.String() == raw
}

// Kind selects one of the two queues; each has its own review permission.
type Kind string

const (
	Fuelings Kind = "FUELING"
	Expenses Kind = "EXPENSE"
)

// OperationTypes are the signed operations one queue may hold.
func (k Kind) OperationTypes() []string {
	switch k {
	case Fuelings:
		return []string{fueling.OperationType, fueling.CorrectOperation, fueling.CancelOperation}
	case Expenses:
		return []string{expense.OperationType}
	}
	return nil
}

// Policy is the unchanged review permission of the record the item holds.
func (k Kind) Policy(write bool) access.Policy {
	switch k {
	case Fuelings:
		return fueling.ReviewPolicy(write)
	case Expenses:
		if write {
			return expense.ReviewPolicy(expense.ReviewDecide)
		}
		return expense.ReviewPolicy(expense.ReviewRead)
	}
	return access.Policy{}
}

// Codes a fueling or direct expense is held with. A held correction or
// cancellation has its own two codes.
const (
	PermissionChanged = "PERMISSION_CHANGED"
	AssetUnavailable  = "ASSET_UNAVAILABLE"
	OrphanReference   = "ORPHAN_REFERENCE"
	StaleRevision     = "STALE_REVISION"
	PeriodLocked      = "PERIOD_LOCKED"
)

func keeperCode(code string) bool {
	return code == syncapp.LateHeldCode || code == syncapp.StateGraceCode || code == syncapp.StatePlanCode || code == PermissionChanged || code == AssetUnavailable
}

func heldCode(operationType, code string) bool {
	switch operationType {
	case fueling.OperationType, expense.OperationType:
		return keeperCode(code) || code == OrphanReference
	case fueling.CorrectOperation, fueling.CancelOperation:
		return code == StaleRevision || code == PeriodLocked
	}
	return false
}

// CurrentHold reports whether an intake outcome of a current member is one of
// the two holds a changed right or a disposed asset produces.
func CurrentHold(outcome syncapp.Outcome) bool {
	return outcome.Result == protocol.AcceptedForReview && (outcome.Code == PermissionChanged || outcome.Code == AssetUnavailable) && outcome.EntityRevision == nil && canonicalID(outcome.ReviewItemID)
}

// Keeper retains the exact signed operation of one cost for review inside the
// borrowed intake transaction. It stores no fueling, expense or reading.
type Keeper interface {
	syncapp.ReviewProof
	HoldTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, asset, code string) (syncapp.Outcome, error)
}

// Proofs routes one held outcome to the owner that retained it: an unknown
// trip to the trip owner, an earlier plan to the plan owner when installed and
// everything else to the keeper.
type Proofs struct {
	private
	Keeper         Keeper
	Orphans, Plans syncapp.ReviewProof
}

func (p Proofs) CheckHeldTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation, outcome syncapp.Outcome) error {
	switch {
	case outcome.Code == OrphanReference && p.Orphans != nil:
		return p.Orphans.CheckHeldTx(ctx, db, source, op, outcome)
	case outcome.Code == syncapp.StatePlanCode && p.Plans != nil:
		return p.Plans.CheckHeldTx(ctx, db, source, op, outcome)
	case p.Keeper != nil:
		return p.Keeper.CheckHeldTx(ctx, db, source, op, outcome)
	}
	return syncapp.ErrUnavailable
}

func (p Proofs) CheckOwnReceiptTx(ctx context.Context, db syncapp.DBTX, source syncapp.Source, op protocol.Operation) (bool, error) {
	if p.Keeper != nil {
		if own, err := p.Keeper.CheckOwnReceiptTx(ctx, db, source, op); own || err != nil {
			return own, err
		}
	}
	if p.Plans != nil {
		return p.Plans.CheckOwnReceiptTx(ctx, db, source, op)
	}
	return false, nil
}

// Acceptance is the one accepted resolution a held cost is stored under.
type Acceptance struct {
	private
	ResolutionID string
	ReceivedAt   time.Time
}

// Owner stores the original record of an accepted held operation through its
// module's ordinary insert, in the resolving transaction. BlockedTx only reads
// and names why the record can no longer be stored, or returns an empty string.
// AcceptHeldTx takes the asset lock of every cost insert and decides again.
type Owner interface {
	BlockedTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation) (string, error)
	AcceptHeldTx(ctx context.Context, db syncapp.DBTX, scope kernel.OrgScope, source syncapp.Source, op protocol.Operation, acceptance Acceptance) error
}

// Reasons an item can only be refused.
const (
	BlockedChange   = "HELD_CHANGE"
	BlockedIdentity = "IDENTITY_TAKEN"
	BlockedReading  = "READING_DOES_NOT_FIT"
	BlockedAsset    = "ASSET_IN_DRAFT"
)

func knownBlock(reason string) bool {
	return slices.Contains([]string{"", BlockedChange, BlockedIdentity, BlockedReading, BlockedAsset}, reason)
}

// Person is one canonical employee as the reviewer sees it.
type Person struct {
	private
	EmployeeID, Name string
}

// Reading is the declared meter value of a held fueling.
type Reading struct {
	private
	Kind  string
	Value int64
}

// Cost is the signed content of one held operation. Quantity is in thousandths
// of the product unit and money in centavos, as everywhere else.
type Cost struct {
	private
	EntityID                          string
	Product, Unit, Fill, Payment      string
	Category, Payer                   string
	Quantity, Paid, Company, Revision *int64
	PlaceName, MissingReason, Reason  *string
	Reading                           *Reading
}

// Trip is the trip a cost names. A stored trip of the same vehicle and author
// is linked on acceptance; any other identifier stays unlinked.
type Trip struct {
	private
	TripID   string
	Linkable bool
}

// Item states, shared with every other review queue.
const (
	Open     = "OPEN"
	Expired  = "EXPIRED_UNRESOLVED"
	Accepted = "RESOLVED_ACCEPTED"
	Refused  = "RESOLVED_REFUSED"
)

// View is the reviewer's read of one held cost.
type View struct {
	private
	ReviewItemID, OperationID, OperationType, PayloadDigest, Code, State string
	Revision                                                             int64
	ReceivedAt, ExpiresAt                                                time.Time
	Declared                                                             orgtime.Declaration
	AssetID, AssetLabel                                                  string
	Author                                                               Person
	Responsible                                                          *Person
	// Own: the reader signed the item or is responsible for it.
	Own        bool
	Blocked    string
	Cost       Cost
	Trip       *Trip
	Resolution *protocol.ReviewResolution
}

// Validate checks the complete projection of one item.
func (v View) Validate(kind Kind) error {
	for _, id := range []string{v.ReviewItemID, v.OperationID, v.AssetID, v.Author.EmployeeID, v.Cost.EntityID} {
		if !canonicalID(id) {
			return ErrUnavailable
		}
	}
	change := v.OperationType == fueling.CorrectOperation || v.OperationType == fueling.CancelOperation
	if !slices.Contains(kind.OperationTypes(), v.OperationType) || !heldCode(v.OperationType, v.Code) || !knownBlock(v.Blocked) || change != (v.Blocked == BlockedChange) ||
		v.ReceivedAt.IsZero() || !v.ExpiresAt.After(v.ReceivedAt) || v.Declared.OccurredAt.IsZero() || v.Declared.EntryZone == "" || v.AssetLabel == "" ||
		v.Responsible != nil && !canonicalID(v.Responsible.EmployeeID) || v.Trip != nil && !canonicalID(v.Trip.TripID) {
		return ErrUnavailable
	}
	if v.State == Open || v.State == Expired {
		if v.Revision != 1 || v.Resolution != nil {
			return ErrUnavailable
		}
		return nil
	}
	if v.Revision != 2 || v.Resolution == nil || v.State != Accepted && v.State != Refused {
		return ErrUnavailable
	}
	r := v.Resolution.Snapshot()
	resolved, err := orgtime.ParseInstant(r.ResolvedAt)
	if err != nil || resolved.Before(v.ReceivedAt) || r.OperationID != v.OperationID || r.PayloadDigest != v.PayloadDigest || r.ReviewItemID != v.ReviewItemID ||
		(v.State == Accepted) != (r.Outcome == protocol.ReviewAccepted) || v.State == Accepted && (change || r.EntityRevision == nil || *r.EntityRevision != 1) {
		return ErrUnavailable
	}
	return nil
}
