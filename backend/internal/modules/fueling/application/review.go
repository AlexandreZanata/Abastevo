package application

import (
	"context"
	"errors"
	"time"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	reviewapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

var (
	ErrPeriodLocked         = errors.New("fueling: reporting period locked")
	ErrWarningNotesRequired = errors.New("fueling: notes required for recorded warnings")
	ErrDuplicateUnresolved  = errors.New("fueling: duplicate suspicion unresolved")
)

func ReviewPolicy(write bool) access.Policy {
	policy := access.Policy{Permission: "fuel.fueling.review", Capability: "organizations", Effect: access.Read}
	if write {
		policy.Effect, policy.Fresh = access.ConfigurationWrite, true
	}
	return policy
}

// VoidPolicy covers BR-AMD-003: the same people who amend approved records.
func VoidPolicy(write bool) access.Policy {
	policy := ReviewPolicy(write)
	policy.Permission = "fuel.fueling.amend"
	return policy
}

// An approved fueling leaves every total through one more ledger entry. The
// review lifecycle shared with the devices ends at APPROVED, so the entry
// belongs to the amendment rules and not to that lifecycle.
const (
	Void   review.Kind  = "VOID"
	Voided review.State = review.State(amend.StateVoided)
)

// ParseState also accepts the end state of a voided fueling.
func ParseState(raw string) (review.State, error) {
	if raw == string(Voided) {
		return Voided, nil
	}
	return review.ParseState(raw)
}

// reviewed cuts what the amendment rules added after the approval: approved
// proposals and then, as the last entry, a void.
func reviewed(history []review.Entry) []review.Entry {
	end := len(history)
	if end > 0 && history[end-1].Kind == Void {
		end--
	}
	for end > 0 && history[end-1].Kind == Amend {
		end--
	}
	return history[:end]
}

// Standing replays a stored history. Each approved proposal is the next
// approved version, and a void is only ever the last entry.
func Standing(history []review.Entry) (int64, review.State, error) {
	cases := reviewed(history)
	current, err := review.Replay(cases)
	if err != nil || len(cases) == 0 {
		return 0, "", ErrUnavailable
	}
	revision, state := current.Revision(), current.State()
	for _, entry := range history[len(cases):] {
		if state != review.Approved {
			return 0, "", ErrUnavailable
		}
		if entry.Kind == Void {
			state = Voided
			continue
		}
		if revision++; entry.Revision != revision || entry.State != review.Approved {
			return 0, "", ErrUnavailable
		}
	}
	return revision, state, nil
}

// ReviewedVersion is the version that the review itself approved. Its earlier
// approvals stay in the history after an amendment.
func ReviewedVersion(history []review.Entry) int64 {
	cases := reviewed(history)
	if len(cases) == 0 {
		return 0
	}
	return cases[len(cases)-1].Revision
}

// settled reports a fueling that only the amendment rules still change.
func settled(history []review.Entry) (bool, error) {
	_, _, err := Standing(history)
	return err == nil && len(reviewed(history)) != len(history), err
}

// VoidInput takes an approved fueling out of costs and indicators.
type VoidInput struct {
	ExpectedSequence int64  `json:"sequence"`
	Reason           string `json:"reason"`
	FuelEnteredTank  bool   `json:"fuel_entered_tank"`
}

// CheckVoid decides a void of the record the actor read (BR-AMD-003/004). The
// actor neither wrote nor drove the fueling.
func CheckVoid(view ReviewView, facts review.Facts, period amend.Period, actorID string, at time.Time, input VoidInput) error {
	if input.ExpectedSequence < 1 {
		return review.ErrInvalid
	}
	if err := facts.Independent(); err != nil {
		return err
	}
	if input.ExpectedSequence != view.Sequence || view.State != review.Approved || view.OpenAmendment() != nil {
		return review.ErrConflict
	}
	_, err := amend.Decide(
		amend.Facts{RecordID: view.FuelingID, State: amend.StateApproved, Effective: view.Revision, Latest: view.Revision, ReportingDay: view.ReportingDay, Period: period},
		amend.Request{Intent: amend.IntentVoid, Expected: view.Revision, Base: view.Revision, ActorID: actorID, At: at, Reason: input.Reason, Authority: amend.Authority{Void: true}})
	return amendmentError(err)
}

type ReviewInput struct {
	Kind             review.Kind
	ExpectedSequence int64
	Reason           string
	WarningNotes     map[string]string
	FuelEnteredTank  *bool
	// Exception passes the budget lines that it names (B-BR-EMP-791). It leaves
	// the request digest alone while empty, for a retry across an upgrade.
	Exception *budget.Exception `json:",omitempty"`
}

type ReviewStatus struct {
	Sequence int64        `json:"sequence"`
	State    review.State `json:"state"`
	// ApprovalStep numbers an approval that still needs another person. The
	// review stays open (B-BR-EMP-747).
	ApprovalStep int `json:"approval_step,omitempty"`
}

type ReviewFilter struct {
	AfterID string
	Limit   int
	History bool
	// TripID lists only the fuelings of that trip (B-BR-EMP-707).
	TripID string
}

type ReviewItem struct {
	ReviewStatus
	FuelingID    string `json:"fueling_id"`
	AssetID      string `json:"asset_id"`
	ReportingDay string `json:"reporting_day"`
	Product      string `json:"product"`
	Unit         string `json:"unit"`
	Quantity     int64  `json:"quantity,string"`
	PaidCentavos int64  `json:"paid_centavos,string"`
	// AmendmentPending marks an approved fueling with an open proposal, which
	// waits in the same queue (B-BR-EMP-765).
	AmendmentPending bool `json:"amendment_pending,omitempty"`
}

// TripPurchase groups approved purchases for one product and unit. It
// carries no measured consumption or usage allocation (BR-FUEL-038).
type TripPurchase struct {
	Product      string `json:"product"`
	Unit         string `json:"unit"`
	Quantity     string `json:"quantity"`
	PaidCentavos string `json:"paid_centavos"`
	Count        int64  `json:"count"`
}

type ReviewPage struct {
	TripPurchases []TripPurchase
	Items         []ReviewItem
	NextID        string
}

type RevisionEvidence struct {
	Revision          int64  `json:"revision"`
	Fill              string `json:"fill"`
	ReceiptDocumentID string `json:"receipt_document_id,omitempty"`
	ReadingNeedsCheck bool   `json:"reading_needs_check"`
}

type ReviewEntry struct {
	RevisionEvidence
	Quantity     int64 `json:"quantity,string"`
	PaidCentavos int64 `json:"paid_centavos,string"`
	ReviewStatus
	Kind            review.Kind       `json:"kind"`
	Reason          string            `json:"reason"`
	RecordedAt      string            `json:"recorded_at"`
	WarningNotes    map[string]string `json:"warning_notes"`
	FuelEnteredTank *bool             `json:"fuel_entered_tank"`
}

type ReviewAttachment struct {
	DocumentID   string `json:"document_id"`
	StorageState string `json:"storage_state"`
}

type ReviewView struct {
	TankNumber int32  `json:"tank_number,omitempty"`
	TankReason string `json:"tank_reason,omitempty"`
	RevisionEvidence
	LinkedToTrip bool `json:"linked_to_trip,omitempty"`
	// Who paid and how, as the author recorded: the reviewer decides a company
	// cost or an employee reimbursement from it.
	Payer         string `json:"payer,omitempty"`
	PaymentMethod string `json:"payment_method,omitempty"`
	ReviewItem
	History     []ReviewEntry      `json:"history"`
	Attachments []ReviewAttachment `json:"attachments"`
	// ReceiptMatches is present while another cost carries the same receipt.
	ReceiptMatches     []reviewapp.ReceiptMatch `json:"receipt_matches,omitempty"`
	Duplicates         []ReviewDuplicate        `json:"duplicates"`
	Warnings           []string                 `json:"warnings"`
	SuspectedDuplicate bool                     `json:"suspected_duplicate"`
	// Voidable tells the panel to offer the void and a correction to this
	// member. An open proposal takes both away.
	Voidable bool `json:"voidable"`
	// Amendments are the proposed corrections, the last one first.
	Amendments []Amendment `json:"amendments"`
	// AmountLocked says that a card statement line proves the amount paid.
	AmountLocked bool `json:"amount_locked"`
	// Approvals is present while the amount needs more than one person, and
	// afterwards when somebody approved before the last decision.
	Approvals *reviewapp.Approvals `json:"approvals,omitempty"`
	Place     Place                `json:"place"`
	// PlaceLinkable tells the panel to offer the supplier link to this member.
	PlaceLinkable bool `json:"place_linkable"`
}

// DuplicateLimit bounds the similar fuelings one record shows. A suspicion
// beyond it stays pending and appears once the earlier ones are decided.
const DuplicateLimit = 20

// ReviewDuplicate is another fueling of the same asset that looks alike.
// Reason is empty while nobody decided that both are valid.
type ReviewDuplicate struct {
	FuelingID    string       `json:"fueling_id"`
	Revision     int64        `json:"revision"`
	State        review.State `json:"state"`
	OccurredAt   string       `json:"occurred_at"`
	Quantity     int64        `json:"quantity,string"`
	PaidCentavos int64        `json:"paid_centavos,string"`
	Decided      bool         `json:"decided"`
	Reason       string       `json:"reason"`
}

// DuplicateInput keeps both fuelings (BR-FUEL-020). It holds for the two
// revisions the reviewer compared.
type DuplicateInput struct {
	ExpectedSequence int64  `json:"sequence"`
	OtherID          string `json:"other_fueling_id"`
	OtherRevision    int64  `json:"other_revision"`
	Reason           string `json:"reason"`
}

type OwnFuelingValues struct {
	Product      string `json:"product"`
	Unit         string `json:"unit"`
	Quantity     int64  `json:"quantity,string"`
	PaidCentavos int64  `json:"paid_centavos,string"`
	Fill         string `json:"fill"`
}

// OwnReview deliberately omits reviewer notes, evidence and identity.
type OwnReview struct {
	Values *OwnFuelingValues `json:"values,omitempty"`
	ReviewStatus
	FuelingID  string `json:"fueling_id"`
	Revision   int64  `json:"revision"`
	Reason     string `json:"reason"`
	RecordedAt string `json:"recorded_at"`
	DataMode   string `json:"data_mode"`
}

type ReviewService interface {
	ReadOwnReview(context.Context, kernel.OrgScope, organization.CompanyActor, string, string) (OwnReview, error)
	ListReviews(context.Context, kernel.OrgScope, organization.CompanyActor, string, ReviewFilter) (ReviewPage, error)
	ReadReview(context.Context, kernel.OrgScope, organization.CompanyActor, string, string) (ReviewView, error)
	WriteReview(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, ReviewInput) (ReviewStatus, bool, error)
	VoidApproved(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, VoidInput) (ReviewStatus, bool, error)
	KeepBoth(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, DuplicateInput) (ReviewStatus, bool, error)
	AmendmentService
}

// CheckKeepBoth accepts one undecided suspicion of the record the reviewer
// read. It approves neither fueling.
func CheckKeepBoth(view ReviewView, opened, other review.Facts, input DuplicateInput) error {
	if input.ExpectedSequence < 1 || input.OtherRevision < 1 || input.OtherID == "" || input.OtherID == view.FuelingID {
		return review.ErrInvalid
	}
	if !fleet.ValidReason(input.Reason) {
		return review.ErrReasonRequired
	}
	for _, facts := range []review.Facts{opened, other} {
		if err := facts.Independent(); err != nil {
			return err
		}
	}
	if input.ExpectedSequence != view.Sequence {
		return review.ErrConflict
	}
	for _, pair := range view.Duplicates {
		if pair.FuelingID == input.OtherID && pair.Revision == input.OtherRevision && !pair.Decided {
			return nil
		}
	}
	return review.ErrConflict
}

func ApplyReview(history []review.Entry, facts review.Facts, warnings []string, suspectedDuplicate bool, input ReviewInput) (review.Entry, error) {
	if input.Kind.Role() != review.RoleReviewer || input.ExpectedSequence < 1 ||
		(input.Kind == review.Reject) != (input.FuelEnteredTank != nil) ||
		input.Kind != review.Approve && (len(input.WarningNotes) != 0 || input.Exception != nil) || input.Exception != nil && input.Exception.Validate() != nil {
		return review.Entry{}, review.ErrInvalid
	}
	if done, err := settled(history); err != nil {
		return review.Entry{}, err
	} else if done {
		return review.Entry{}, review.ErrConflict
	}
	current, err := review.Replay(history)
	if err != nil {
		return review.Entry{}, ErrUnavailable
	}
	if input.ExpectedSequence != int64(len(history)) {
		return review.Entry{}, review.ErrConflict
	}
	next, err := current.Apply(review.Command{Kind: input.Kind, Revision: current.Revision(), Reason: input.Reason}, facts)
	if err != nil {
		return review.Entry{}, err
	}
	if input.Kind == review.Approve {
		if suspectedDuplicate {
			return review.Entry{}, ErrDuplicateUnresolved
		}
		if err := checkNotes(warnings, input.WarningNotes); err != nil {
			return review.Entry{}, err
		}
	}
	entries := next.History()
	return entries[len(entries)-1], nil
}
