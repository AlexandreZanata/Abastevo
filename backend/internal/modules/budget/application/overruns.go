package application

import (
	"context"
	"errors"
	"time"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/jackc/pgx/v5"
)

var (
	// ErrPolicyConflict is a rule that changed after the person read it.
	ErrPolicyConflict = errors.New("budget: overrun rule changed")
	// ErrExceptionUnneeded is an exception for an approval that passes no line.
	ErrExceptionUnneeded = errors.New("budget: the approval needs no exception")
	// ErrExceptionDenied is a person who may not pass a line for this record.
	ErrExceptionDenied = errors.New("budget: exception denied")
)

// ExceptionReason marks the audit event of an approval that passed a line.
const ExceptionReason = "budget_exception"

// The records whose approval consumes a budget.
const (
	ExpenseSource = "EXPENSE"
	FuelingSource = "FUELING"
)

// Source is the record under decision. A proposed correction is decided on
// its fueling.
type Source struct{ Kind, ID string }

type ExceptionState string

const (
	ExceptionAvailable    ExceptionState = "AVAILABLE"
	ExceptionAboveMaximum ExceptionState = "ABOVE_MAXIMUM"
	ExceptionOtherPerson  ExceptionState = "OTHER_PERSON"
)

// PassedLine is a line of the refusal, for a person who may decide it.
type PassedLine struct {
	d.LineOverrun
	Input
}

// Refusal is an approval that passes these lines (B-BR-EMP-795). State is
// empty while the company allows no exception. Named and the rule are only
// for a person who may decide.
type Refusal struct {
	Lines          []d.LineOverrun
	State          ExceptionState
	PolicyRevision int64
	Maximum        int64
	Named          []PassedLine
}

func (*Refusal) Error() string { return ErrExceeded.Error() }
func (*Refusal) Unwrap() error { return ErrExceeded }

// Allowance says whether a person may pass a line for one record, and the
// delegation that gives the right, empty for an own right.
type Allowance struct {
	Allowed    bool
	Delegation string
}

// Exceptions lets the owner of a review pass a budget line. AllowTx runs
// before the audit event, which may name the delegation that it settles. It
// refuses nobody: a repeated operation answers its first result, and the
// review states its own refusals before RecordTx refuses. Explain says who can
// act after a refusal, outside the transaction that failed.
type Exceptions interface {
	AllowTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor org.CompanyActor, member string, source Source) (Allowance, error)
	RecordTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member, operation string, allowance Allowance, source Source, sequence int64, exception d.Exception) error
	Explain(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member string, source Source, refused error) error
}

// OverrunPolicy is the rule in force. Revision 0 is a company without one.
type OverrunPolicy struct {
	d.OverrunRule
	Revision  int64
	ChangedAt *time.Time
}

// LineException is one approval that passed a line, with the amount above the
// limit at that moment.
type LineException struct {
	OperationID string `json:"operation_id"`
	Kind        string `json:"record_kind"`
	RecordID    string `json:"record_id"`
	Sequence    int64  `json:"sequence"`
	Over        string `json:"over_centavos"`
	Reason      string `json:"reason"`
	RecordedAt  string `json:"recorded_at"`
}

type OverrunService interface {
	ReadOverrunPolicy(context.Context, kernel.OrgScope, org.CompanyActor, string) (OverrunPolicy, error)
	SaveOverrunPolicy(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member, operation string, expected int64, rule d.OverrunRule) (revision int64, replayed bool, err error)
	ListLineExceptions(ctx context.Context, scope kernel.OrgScope, actor org.CompanyActor, member, line, after string, limit int) ([]LineException, string, error)
}
