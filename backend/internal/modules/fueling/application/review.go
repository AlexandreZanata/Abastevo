package application

import (
	"context"
	"errors"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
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

type ReviewInput struct {
	Kind             review.Kind
	ExpectedSequence int64
	Reason           string
	WarningNotes     map[string]string
	FuelEnteredTank  *bool
}

type ReviewStatus struct {
	Sequence int64        `json:"sequence"`
	State    review.State `json:"state"`
}

type ReviewFilter struct {
	AfterID string
	Limit   int
	History bool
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
}

type ReviewPage struct {
	Items  []ReviewItem
	NextID string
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
	RevisionEvidence
	LinkedToTrip bool `json:"linked_to_trip,omitempty"`
	// Who paid and how, as the author recorded: the reviewer decides a company
	// cost or an employee reimbursement from it.
	Payer         string `json:"payer,omitempty"`
	PaymentMethod string `json:"payment_method,omitempty"`
	ReviewItem
	History            []ReviewEntry      `json:"history"`
	Attachments        []ReviewAttachment `json:"attachments"`
	Duplicates         []ReviewDuplicate  `json:"duplicates"`
	Warnings           []string           `json:"warnings"`
	SuspectedDuplicate bool               `json:"suspected_duplicate"`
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
	KeepBoth(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, DuplicateInput) (ReviewStatus, bool, error)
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
		input.Kind != review.Approve && len(input.WarningNotes) != 0 {
		return review.Entry{}, review.ErrInvalid
	}
	current, err := review.Replay(history)
	if err != nil || len(history) == 0 {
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
		if len(input.WarningNotes) != len(warnings) {
			return review.Entry{}, ErrWarningNotesRequired
		}
		for _, code := range warnings {
			if !fleet.ValidReason(input.WarningNotes[code]) {
				return review.Entry{}, ErrWarningNotesRequired
			}
		}
	}
	entries := next.History()
	return entries[len(entries)-1], nil
}
