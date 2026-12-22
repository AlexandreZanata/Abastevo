package application

import (
	"context"
	"errors"
	"slices"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	reviewapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

var ErrPeriodLocked = errors.New("expense: reporting period locked")

type ReviewAction uint8

const (
	ReviewRead ReviewAction = iota + 1
	ReviewDecide
	OwnRead
	OwnResubmit
)

func (a ReviewAction) Own() bool   { return a == OwnRead || a == OwnResubmit }
func (a ReviewAction) Write() bool { return a == ReviewDecide || a == OwnResubmit }

func ReviewPolicy(a ReviewAction) access.Policy {
	switch a {
	case ReviewRead, ReviewDecide:
		policy := access.Policy{Permission: "exp.expense.review", Capability: "organizations", Effect: access.Read}
		if a == ReviewDecide {
			policy.Effect, policy.Fresh = access.ConfigurationWrite, true
		}
		return policy
	case OwnRead:
		return Policy(ReadAction)
	case OwnResubmit:
		return Policy(RecordAction)
	}
	return access.Policy{}
}

type ReviewStatus struct {
	Sequence int64        `json:"sequence"`
	Revision int64        `json:"revision"`
	State    review.State `json:"state"`
	// ApprovalStep numbers an approval that still needs another person. The
	// review stays open (B-BR-EMP-747).
	ApprovalStep int `json:"approval_step,omitempty"`
}

// Amounts uses the same canonical centavos and direct categories as signed intake.
type Amounts struct {
	Category string `json:"category"`
	Payer    string `json:"payer"`
	Paid     string `json:"paid_centavos"`
	Company  string `json:"company_centavos"`
}

func (a Amounts) valid() bool {
	_, err := expense.NewAmounts(&a.Paid, &a.Company)
	return err == nil && slices.Contains(DirectCategories(), a.Category) && (a.Payer == "COMPANY" || a.Payer == "EMPLOYEE")
}

// partial checks an approved amount against the submitted company share. It
// answers "" for an approval in full (B-BR-EMP-750).
func (a Amounts) partial(approved string) (string, error) {
	if approved == "" {
		return "", nil
	}
	if _, err := expense.NewAmounts(&a.Company, &approved); err != nil || approved == "0" {
		return "", review.ErrInvalid
	}
	if approved == a.Company {
		return "", nil
	}
	return approved, nil
}

type ReviewEntry struct {
	ReviewStatus
	// Company stays the submitted share. Approved is the lower amount that
	// this approval accepted, which alone is the cost (B-BR-EMP-751).
	Amounts
	Approved   string      `json:"approved_company_centavos,omitempty"`
	Kind       review.Kind `json:"kind"`
	Reason     string      `json:"reason"`
	RecordedAt string      `json:"recorded_at"`
}

type ReviewItem struct {
	ReviewStatus
	Amounts
	Approved     string `json:"approved_company_centavos,omitempty"`
	ExpenseID    string `json:"expense_id"`
	AssetID      string `json:"asset_id"`
	ReportingDay string `json:"reporting_day"`
}

type ReviewAttachment struct {
	DocumentID   string `json:"document_id"`
	StorageState string `json:"storage_state"`
}

type ReviewView struct {
	LinkedToTrip bool `json:"linked_to_trip,omitempty"`
	// Approvals is present while the amount needs more than one person, and
	// afterwards when somebody approved before the last decision.
	Approvals *reviewapp.Approvals `json:"approvals,omitempty"`
	ReviewItem
	History     []ReviewEntry      `json:"history"`
	Attachments []ReviewAttachment `json:"attachments"`
	// ReceiptMatches is present for a reviewer while another cost carries the
	// same receipt.
	ReceiptMatches []reviewapp.ReceiptMatch `json:"receipt_matches,omitempty"`
}

type ReviewInput struct {
	ExpectedSequence int64
	Decision         review.Kind
	Reason           string
	Correction       *Amounts
	// Approved is the company amount that an approval accepts. It leaves the
	// request digest alone while empty, for a retry across an upgrade.
	Approved string `json:",omitempty"`
	// Exception passes the budget lines that it names (B-BR-EMP-791).
	Exception *budget.Exception `json:",omitempty"`
}

type ReviewFilter struct {
	AfterID string
	Limit   int
	History bool
	// State lists one latest state, decided ones included, and TripID only
	// the costs of that trip (B-BR-EMP-707..708); both are the reviewer's.
	State  review.State
	TripID string
}

type ReviewPage struct {
	Items  []ReviewItem
	NextID string
}

type ReviewService interface {
	ListReviews(context.Context, kernel.OrgScope, organization.CompanyActor, string, ReviewAction, ReviewFilter) (ReviewPage, error)
	ReadReview(context.Context, kernel.OrgScope, organization.CompanyActor, string, ReviewAction, string) (ReviewView, error)
	WriteReview(context.Context, kernel.OrgScope, organization.CompanyActor, string, ReviewAction, string, string, ReviewInput) (ReviewStatus, bool, error)
}

// ReplayReview verifies that only a new author revision can change money.
func ReplayReview(entries []ReviewEntry) (review.Case, error) {
	if len(entries) == 0 {
		return review.Case{}, ErrUnavailable
	}
	history := make([]review.Entry, 0, len(entries))
	for i, e := range entries {
		if e.Sequence != int64(i+1) || !e.Amounts.valid() || (i > 0 && e.Kind != review.Resubmit && e.Amounts != entries[i-1].Amounts) {
			return review.Case{}, ErrUnavailable
		}
		if e.Approved != "" {
			if lower, err := e.partial(e.Approved); err != nil || lower == "" || e.Kind != review.Approve || e.Reason == "" {
				return review.Case{}, ErrUnavailable
			}
		}
		history = append(history, review.Entry{Kind: e.Kind, Revision: e.Revision, State: e.State, Reason: e.Reason})
	}
	current, err := review.Replay(history)
	if err != nil || entries[0].Kind != review.Submit {
		return review.Case{}, ErrUnavailable
	}
	return current, nil
}

// ApplyDecision keeps the submitted revision separate from the expected head
// sequence, so an old approval cannot judge a later resubmission.
func ApplyDecision(history []ReviewEntry, facts review.Facts, input ReviewInput) (ReviewEntry, error) {
	if input.ExpectedSequence < 1 || (input.Decision != review.Resubmit && input.Decision.Role() != review.RoleReviewer) || (input.Decision == review.Resubmit) != (input.Correction != nil) ||
		input.Decision != review.Approve && (input.Approved != "" || input.Exception != nil) || input.Exception != nil && input.Exception.Validate() != nil {
		return ReviewEntry{}, review.ErrInvalid
	}
	current, err := ReplayReview(history)
	if err != nil {
		return ReviewEntry{}, err
	}
	if input.ExpectedSequence != int64(len(history)) {
		return ReviewEntry{}, review.ErrConflict
	}
	amounts := history[len(history)-1].Amounts
	if input.Correction != nil {
		if !input.Correction.valid() {
			return ReviewEntry{}, review.ErrInvalid
		}
		amounts = *input.Correction
	}
	next, err := current.Apply(review.Command{Kind: input.Decision, Reason: input.Reason, Revision: current.Revision()}, facts)
	if err != nil {
		return ReviewEntry{}, err
	}
	approved, err := amounts.partial(input.Approved)
	if err != nil {
		return ReviewEntry{}, err
	}
	if approved != "" && input.Reason == "" {
		return ReviewEntry{}, review.ErrReasonRequired
	}
	return ReviewEntry{ReviewStatus: ReviewStatus{Sequence: input.ExpectedSequence + 1, Revision: next.Revision(), State: next.State()}, Kind: input.Decision, Reason: input.Reason, Amounts: amounts, Approved: approved}, nil
}
