package application

import (
	"context"
	"errors"
	"slices"
	"time"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	exact "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgvalue/domain"
	reviewapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// Amend is the entry of an approved proposal (B-BR-EMP-761). Like the void, it
// belongs to the amendment rules and not to the lifecycle of the devices.
const Amend review.Kind = "AMEND"

// SimilarWarning asks the approver why the proposed values, which look like
// another fueling, are right.
const SimilarWarning = "SIMILAR_FUELING"

type AmendmentState string

const (
	AmendmentPending   AmendmentState = "PENDING"
	AmendmentApproved  AmendmentState = "APPROVED"
	AmendmentRefused   AmendmentState = "REFUSED"
	AmendmentWithdrawn AmendmentState = "WITHDRAWN"
)

const (
	ApproveAmendment = "APPROVE"
	RefuseAmendment  = "REFUSE"
)

// Amendment is one proposed correction of an approved fueling. Sequence names
// the review entry of the version it corrects. It names nobody; Mine tells the
// member that the proposal is theirs.
type Amendment struct {
	ID             string         `json:"amendment_id"`
	State          AmendmentState `json:"state"`
	Sequence       int64          `json:"sequence"`
	Quantity       int64          `json:"quantity,string"`
	PaidCentavos   int64          `json:"paid_centavos,string"`
	Fill           string         `json:"fill"`
	Reason         string         `json:"reason"`
	RecordedAt     string         `json:"recorded_at"`
	Mine           bool           `json:"mine"`
	DecisionReason string         `json:"decision_reason"`
	DecidedAt      string         `json:"decided_at,omitempty"`
	// What the approver of an open proposal answers and compares.
	Warnings  []string             `json:"warnings"`
	Similar   []ReviewDuplicate    `json:"similar"`
	Approvals *reviewapp.Approvals `json:"approvals,omitempty"`
}

type AmendmentInput struct {
	ExpectedSequence int64  `json:"sequence"`
	Quantity         int64  `json:"quantity"`
	PaidCentavos     int64  `json:"paid_centavos"`
	Fill             string `json:"fill"`
	Reason           string `json:"reason"`
}

// AmendmentDecision names the proposal on screen, because two of them can
// follow one another over the same approved version.
type AmendmentDecision struct {
	ID               string            `json:"amendment_id"`
	ExpectedSequence int64             `json:"sequence"`
	Decision         string            `json:"decision"`
	Reason           string            `json:"reason"`
	WarningNotes     map[string]string `json:"warning_notes"`
	// Exception passes the budget lines that it names (B-BR-EMP-791).
	Exception *budget.Exception `json:"budget_exception,omitempty"`
}

type AmendmentStatus struct {
	ReviewStatus
	AmendmentID    string         `json:"amendment_id"`
	AmendmentState AmendmentState `json:"amendment_state"`
}

type AmendmentService interface {
	ProposeAmendment(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, AmendmentInput) (AmendmentStatus, bool, error)
	DecideAmendment(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, AmendmentDecision) (AmendmentStatus, bool, error)
	WithdrawAmendment(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation, amendment string, sequence int64) (AmendmentStatus, bool, error)
}

// ParseAmendment reads the values as the author's correction does.
func ParseAmendment(sequence int64, quantity, paid, fill, reason string) (AmendmentInput, error) {
	volume, qerr := exact.ParseQuantityMilli(quantity)
	amount, perr := exact.ParseCentavos(paid)
	level, ferr := fuel.ParseFill(fill)
	if qerr != nil || perr != nil || ferr != nil {
		return AmendmentInput{}, review.ErrInvalid
	}
	return AmendmentInput{ExpectedSequence: sequence, Quantity: volume, PaidCentavos: amount, Fill: string(level), Reason: reason}, nil
}

// OpenAmendment is the proposal that waits for a decision.
func (v ReviewView) OpenAmendment() *Amendment {
	for i := range v.Amendments {
		if v.Amendments[i].State == AmendmentPending {
			return &v.Amendments[i]
		}
	}
	return nil
}

// CheckProposal decides a proposal over the version the actor read. Whoever
// approves it is another person, so the author of the fueling may propose.
func CheckProposal(view ReviewView, period amend.Period, actorID string, at time.Time, input AmendmentInput) error {
	if input.ExpectedSequence < 1 {
		return review.ErrInvalid
	}
	if input.ExpectedSequence != view.Sequence || view.State != review.Approved || view.OpenAmendment() != nil {
		return review.ErrConflict
	}
	if input.Quantity == view.Quantity && input.PaidCentavos == view.PaidCentavos && input.Fill == view.Fill {
		return review.ErrInvalid
	}
	if view.AmountLocked && input.PaidCentavos != view.PaidCentavos {
		return review.ErrConflict
	}
	_, err := amend.Decide(
		amend.Facts{RecordID: view.FuelingID, State: amend.StateApproved, Effective: view.Revision, Latest: view.Revision, ReportingDay: view.ReportingDay, Period: period},
		amend.Request{Intent: amend.IntentAmend, Expected: view.Revision, Revision: view.Revision + 1, Base: view.Revision, ActorID: actorID, At: at, Reason: input.Reason, Authority: amend.Authority{Amend: true}})
	return amendmentError(err)
}

func amendmentError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, amend.ErrReasonRequired), errors.Is(err, amend.ErrReasonInvalid):
		return review.ErrReasonRequired
	case errors.Is(err, amend.ErrPeriodLocked):
		return ErrPeriodLocked
	}
	return ErrUnavailable
}

// proposalOnScreen is the open proposal that a command names.
func proposalOnScreen(view ReviewView, period amend.Period, id string, sequence int64) (*Amendment, error) {
	if sequence < 1 {
		return nil, review.ErrInvalid
	}
	open := view.OpenAmendment()
	if open == nil || open.ID != id || sequence != view.Sequence {
		return nil, review.ErrConflict
	}
	if period.State == amend.PeriodLocked {
		return nil, ErrPeriodLocked
	}
	return open, nil
}

// CheckAmendmentDecision returns the proposal that the actor may approve or
// refuse. people have a part in it: they decide neither.
func CheckAmendmentDecision(view ReviewView, facts review.Facts, people []string, period amend.Period, at time.Time, input AmendmentDecision) (Amendment, error) {
	approve := input.Decision == ApproveAmendment
	if !approve && (input.Decision != RefuseAmendment || len(input.WarningNotes) != 0 || input.Exception != nil) || input.Exception != nil && input.Exception.Validate() != nil {
		return Amendment{}, review.ErrInvalid
	}
	if err := facts.Independent(); err != nil {
		return Amendment{}, err
	}
	for _, employee := range facts.Actor.Employees {
		if slices.Contains(people, employee) {
			return Amendment{}, review.ErrSelfApproval
		}
	}
	if (!approve || input.Reason != "") && !fleet.ValidReason(input.Reason) {
		return Amendment{}, review.ErrReasonRequired
	}
	open, err := proposalOnScreen(view, period, input.ID, input.ExpectedSequence)
	if err != nil || !approve {
		if err != nil {
			return Amendment{}, err
		}
		return *open, nil
	}
	if view.AmountLocked && open.PaidCentavos != view.PaidCentavos {
		return Amendment{}, review.ErrConflict
	}
	if err := checkNotes(open.Warnings, input.WarningNotes); err != nil {
		return Amendment{}, err
	}
	_, err = amend.Resolve(
		amend.Facts{RecordID: view.FuelingID, State: amend.StateInReview, Effective: view.Revision, Latest: view.Revision + 1, ReportingDay: view.ReportingDay, Period: period},
		amend.Review{Revision: view.Revision + 1, Result: amend.StateApproved, At: at})
	return *open, amendmentError(err)
}

// CheckWithdrawal lets the proposer end the proposal.
func CheckWithdrawal(view ReviewView, period amend.Period, id string, sequence int64) error {
	open, err := proposalOnScreen(view, period, id, sequence)
	if err == nil && !open.Mine {
		return review.ErrForbidden
	}
	return err
}

// checkNotes asks one note for each warning and no other.
func checkNotes(warnings []string, notes map[string]string) error {
	if len(notes) != len(warnings) {
		return ErrWarningNotesRequired
	}
	for _, code := range warnings {
		if !fleet.ValidReason(notes[code]) {
			return ErrWarningNotesRequired
		}
	}
	return nil
}
