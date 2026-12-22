package application

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain/payable"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// ReimbursementAction separates finance work from an employee's own list
// (B-BR-EMP-666..669).
type ReimbursementAction uint8

const (
	ReimbursementRead ReimbursementAction = iota + 1
	ReimbursementWrite
	ReimbursementOwn
)

// ReimbursementPolicy reads under the recording permission: the catalog
// grants no separate payable read (EDR-410).
func ReimbursementPolicy(a ReimbursementAction) access.Policy {
	policy := access.Policy{Permission: "fin.payment.record", Capability: "organizations", Effect: access.Read}
	switch a {
	case ReimbursementRead:
		return policy
	case ReimbursementWrite:
		policy.Effect, policy.Fresh = access.ConfigurationWrite, true
		return policy
	case ReimbursementOwn:
		return Policy(ReadAction)
	}
	return access.Policy{}
}

// Overpaid is what a voided expense leaves after its payment: nothing is owed
// and the recorded amount waits for its return.
const Overpaid payable.State = "OVERPAID"

// ReimbursementState derives the state from the two amounts and never stores it.
func ReimbursementState(due, paid int64) payable.State {
	switch {
	case paid > due:
		return Overpaid
	case paid == due:
		return payable.Settled
	case paid == 0:
		return payable.Open
	}
	return payable.PartiallySettled
}

type EntryKind string

const (
	Payment  EntryKind = "PAYMENT"
	Reversal EntryKind = "REVERSAL"
)

type Reimbursement struct {
	ExpenseID    string        `json:"expense_id"`
	Source       string        `json:"source"`
	Category     string        `json:"category"`
	AssetID      string        `json:"asset_id"`
	ReportingDay string        `json:"reporting_day"`
	EmployeeID   string        `json:"employee_id"`
	EmployeeName string        `json:"employee_name"`
	State        payable.State `json:"state"`
	Revision     int64         `json:"revision"`
	Due          string        `json:"due_centavos"`
	Paid         string        `json:"paid_centavos"`
	Remaining    string        `json:"remaining_centavos"`
}

type ReimbursementEntry struct {
	ID         string    `json:"entry_id"`
	Kind       EntryKind `json:"kind"`
	Amount     string    `json:"amount_centavos"`
	PaidOn     string    `json:"paid_on"`
	Method     string    `json:"method"`
	Note       string    `json:"note"`
	ReversedID string    `json:"reversed_entry_id,omitempty"`
	RecordedAt string    `json:"recorded_at"`
}

type ReimbursementView struct {
	Reimbursement
	Entries []ReimbursementEntry `json:"entries"`
}

type ReimbursementPage struct {
	Items        []Reimbursement
	OpenRecords  int64
	OpenCentavos string
	NextID       string
}

// PaymentInput is either a payment or, with ReversedID, the reversal of one.
type PaymentInput struct {
	Revision   int64  `json:"revision"`
	Amount     string `json:"amount_centavos,omitempty"`
	PaidOn     string `json:"paid_on,omitempty"`
	Method     string `json:"method,omitempty"`
	Note       string `json:"note,omitempty"`
	ReversedID string `json:"reversed_entry_id,omitempty"`
}

// ReimbursementFacts is the locked current state a new entry is judged by.
type ReimbursementFacts struct {
	Due, Paid, Revision int64
	ReportingDay, Today string
	Own                 bool
	Entries             []ReimbursementEntry
}

// Admit decides one entry and returns its kind and exact amount. The order is
// the same for both kinds: beneficiary, revision, then the entry itself.
func (f ReimbursementFacts) Admit(in PaymentInput) (EntryKind, int64, error) {
	switch {
	case f.Own:
		return "", 0, review.ErrSelfApproval
	case in.Revision != f.Revision:
		return "", 0, review.ErrConflict
	case !noteValid(in.Note):
		return "", 0, review.ErrInvalid
	}
	if in.ReversedID == "" {
		amounts, err := expense.NewAmounts(&in.Amount, &in.Amount)
		if err != nil || amounts.CompanyCentavos() < 1 || amounts.CompanyCentavos() > f.Due-f.Paid || !methodKnown(in.Method) || !f.payable(in.PaidOn) {
			return "", 0, review.ErrInvalid
		}
		return Payment, amounts.CompanyCentavos(), nil
	}
	if in.Amount != "" || in.PaidOn != "" || in.Method != "" || in.Note == "" {
		return "", 0, review.ErrInvalid
	}
	var paid *ReimbursementEntry
	for i, e := range f.Entries {
		if e.Kind == Reversal && e.ReversedID == in.ReversedID {
			return "", 0, review.ErrConflict
		}
		if e.Kind == Payment && e.ID == in.ReversedID {
			paid = &f.Entries[i]
		}
	}
	if paid == nil {
		return "", 0, ErrNotFound
	}
	amounts, err := expense.NewAmounts(&paid.Amount, &paid.Amount)
	if err != nil {
		return "", 0, ErrUnavailable
	}
	return Reversal, amounts.CompanyCentavos(), nil
}

// payable reports a real calendar day between the cost and today. Canonical
// days of the supported years compare in text order.
func (f ReimbursementFacts) payable(day string) bool {
	t, err := time.Parse(time.DateOnly, day)
	return err == nil && t.Format(time.DateOnly) == day && day >= f.ReportingDay && day <= f.Today
}

func methodKnown(m string) bool {
	switch m {
	case "PIX", "TRANSFER", "CASH", "PAYROLL", "OTHER":
		return true
	}
	return false
}

// noteValid accepts an empty note or one readable line of at most 280 scalars.
func noteValid(note string) bool {
	return note == "" || utf8.ValidString(note) && utf8.RuneCountInString(note) <= review.MaxReasonScalars &&
		strings.TrimSpace(note) == note && strings.IndexFunc(note, unicode.IsControl) < 0
}

type ReimbursementService interface {
	ListReimbursements(context.Context, kernel.OrgScope, organization.CompanyActor, string, ReimbursementAction, ReviewFilter) (ReimbursementPage, error)
	ReadReimbursement(context.Context, kernel.OrgScope, organization.CompanyActor, string, string) (ReimbursementView, error)
	RecordReimbursement(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, PaymentInput) (int64, bool, error)
}
