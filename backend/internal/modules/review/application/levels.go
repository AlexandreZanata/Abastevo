package application

import (
	"context"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/jackc/pgx/v5"
)

// The costs whose approval may need more than one person (EMP-APPR-002).
const (
	FuelingApproval = "FUELING"
	ExpenseApproval = "EXPENSE"
	// A proposed correction of an approved fueling, by its own amount.
	FuelingAmendmentApproval = "FUELING_AMENDMENT"
	// The selected quote of a work order, by its amount (BR-MAINT-022).
	WorkOrderApproval = "WORK_ORDER"
)

// ApprovalSource is one version of a cost, as the reviewer read it.
type ApprovalSource struct {
	Kind, ID                   string
	Revision, Sequence, Amount int64
	// Approved is the lower amount that this approval accepts, 0 in full. The
	// limits always judge Amount, which is what was submitted (B-BR-EMP-752).
	Approved int64
}

// KeepsLowest answers whether this approval keeps the lowest amount that an
// earlier one gave, or lowers it. 0 means that nobody gave less than Amount.
func (s ApprovalSource) KeepsLowest(lowest int64) bool {
	approved := s.Approved
	if approved == 0 {
		approved = s.Amount
	}
	return lowest == 0 || approved <= lowest
}

// Approvals is what a reviewer sees of the approvals of one version. Required
// is 0 when the review is over. OpenToYou says whether this person may give
// the next one.
type Approvals struct {
	Required  int            `json:"required,omitempty"`
	Given     []ApprovalStep `json:"given"`
	OpenToYou bool           `json:"open_to_you"`
}

type ApprovalStep struct {
	RecordedAt   string            `json:"recorded_at"`
	Reason       string            `json:"reason"`
	WarningNotes map[string]string `json:"warning_notes"`
	// Approved is the company amount of an expense, when less than submitted.
	Approved string `json:"approved_company_centavos,omitempty"`
}

// StepResult answers one approval that was not the last.
type StepResult struct {
	Sequence, Revision int64
	Step               int
}

// LaterApproval answers whether a person may give an approval after the ones
// of these people: it needs the review of every record of the company, as
// their own right or from someone with no part in the cost.
type LaterApproval func(people []string) (bool, error)

// ApprovalLevels decides, inside the transaction of a review, whether one more
// approval is the last one. AllowedTx runs before the audit event, which names
// the delegation it settles; its answer goes to ApproveTx.
type ApprovalLevels interface {
	AllowedTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source ApprovalSource, later LaterApproval) (bool, error)
	ApproveTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source ApprovalSource, member, operation, reason string, notes []byte, allowed bool) (last bool, err error)
	StepTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source ApprovalSource, operation string) (StepResult, error)
	ReadTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source ApprovalSource, member string, pending bool, later LaterApproval) (*Approvals, error)
}

const maxApprovalLimit = 1_000_000_000_000

var (
	ErrPolicyInvalid  = errors.New("approval policy: invalid limits")
	ErrPolicyConflict = errors.New("approval policy: revision changed")
)

// ApprovalLimits are the amounts, in centavos, from which a second and a third
// person approve a cost. Zero means no limit.
type ApprovalLimits struct {
	Second, Third int64
}

func (l ApprovalLimits) Validate() error {
	if l.Second < 0 || l.Third < 0 || l.Second > maxApprovalLimit || l.Third > maxApprovalLimit || l.Third > 0 && (l.Second == 0 || l.Third <= l.Second) {
		return ErrPolicyInvalid
	}
	return nil
}

// ApprovalPolicy is the policy in force. Default is the number of approvals of
// any amount, which the company settings hold.
type ApprovalPolicy struct {
	ApprovalLimits
	Revision  int64
	Default   int
	ChangedAt *time.Time
}

// ApprovalLimitsPolicy is the right to change the company settings, where the
// default number of approvals already is. Finance approves costs, so it does
// not decide who else must (EDR-431).
func ApprovalLimitsPolicy(write bool) access.Policy {
	policy := access.Policy{Permission: "org.settings.manage", Capability: "organizations", Effect: access.Read}
	if write {
		policy.Effect, policy.Fresh = access.ConfigurationWrite, true
	}
	return policy
}

type ApprovalPolicyService interface {
	ReadApprovalPolicy(context.Context, kernel.OrgScope, PeriodActor, string) (ApprovalPolicy, error)
	SaveApprovalPolicy(ctx context.Context, scope kernel.OrgScope, actor PeriodActor, member, operation string, expected int64, limits ApprovalLimits) (revision int64, replayed bool, err error)
}

// ApprovalPolicyAuthority proves the current right in the transaction of the
// read or the change.
type ApprovalPolicyAuthority interface {
	CheckApprovalPolicyTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor PeriodActor, member string, write bool) error
}
