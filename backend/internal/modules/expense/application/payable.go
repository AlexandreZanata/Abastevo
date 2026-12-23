package application

import (
	"context"
	"slices"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain/payable"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// StateOfPayable derives the state of what the company owes a supplier and
// never stores it (B-BR-EMP-825).
func StateOfPayable(owed, paid int64, cancelled bool) payable.State {
	if cancelled {
		return payable.Cancelled
	}
	return ReimbursementState(owed, paid)
}

type PayableKind string

const (
	PayableRecorded     PayableKind = "RECORDED"
	PayablePayment      PayableKind = "PAYMENT"
	PayableReversal     PayableKind = "REVERSAL"
	PayableCancellation PayableKind = "CANCELLATION"
)

// MaxPayableExpenses keeps one payable readable in one answer.
const MaxPayableExpenses = 100

const (
	maxPayableCentavos = 1_000_000_000_000
	maxDocumentScalars = 60
	firstDueDay        = "2000-01-01"
	lastDueDay         = "2099-12-31"
)

type SupplierPayable struct {
	ID           string        `json:"payable_id"`
	SupplierID   string        `json:"supplier_id"`
	SupplierName string        `json:"supplier_name"`
	Document     string        `json:"document_number"`
	DueOn        string        `json:"due_on"`
	Overdue      bool          `json:"overdue"`
	State        payable.State `json:"state"`
	Revision     int64         `json:"revision"`
	Expenses     int64         `json:"expenses"`
	Owed         string        `json:"owed_centavos"`
	Paid         string        `json:"paid_centavos"`
	Remaining    string        `json:"remaining_centavos"`
	SupplierOpen string        `json:"supplier_open_centavos"`
}

// PayableExpense is one cost of a payable, or one that can enter a new one. For
// a new one the supplier is the one proposed; in a payable only a different
// linked one is named (B-BR-EMP-823).
type PayableExpense struct {
	ExpenseID      string `json:"expense_id"`
	Source         string `json:"source"`
	Category       string `json:"category"`
	AssetID        string `json:"asset_id"`
	ReportingDay   string `json:"reporting_day"`
	Amount         string `json:"amount_centavos"`
	PaymentMethod  string `json:"payment_method,omitempty"`
	SupplierID     string `json:"supplier_id,omitempty"`
	SupplierName   string `json:"supplier_name,omitempty"`
	LinkedSupplier string `json:"linked_supplier_name,omitempty"`
}

type PayableEntry struct {
	ID         string      `json:"entry_id"`
	Kind       PayableKind `json:"kind"`
	Amount     string      `json:"amount_centavos,omitempty"`
	PaidOn     string      `json:"paid_on,omitempty"`
	Method     string      `json:"method,omitempty"`
	Note       string      `json:"note"`
	ReversedID string      `json:"reversed_entry_id,omitempty"`
	RecordedAt string      `json:"recorded_at"`
}

type PayableView struct {
	SupplierPayable
	Lines   []PayableExpense `json:"lines"`
	Entries []PayableEntry   `json:"entries"`
}

type PayablePage struct {
	Items           []SupplierPayable
	OpenRecords     int64
	OpenCentavos    string
	OverdueRecords  int64
	OverdueCentavos string
	NextID          string
}

type PayableExpensePage struct {
	Items  []PayableExpense
	NextID string
}

type PayableFilter struct {
	AfterID, SupplierID string
	Limit               int
	History, OnAccount  bool
}

// PayableInput is one command. A new payable names the expenses and the sum the
// person saw; a reversal names the payment it undoes.
type PayableInput struct {
	Kind       PayableKind `json:"kind"`
	Revision   int64       `json:"revision,omitempty"`
	SupplierID string      `json:"supplier_id,omitempty"`
	Document   string      `json:"document_number,omitempty"`
	DueOn      string      `json:"due_on,omitempty"`
	ExpenseIDs []string    `json:"expense_ids,omitempty"`
	Amount     string      `json:"amount_centavos,omitempty"`
	PaidOn     string      `json:"paid_on,omitempty"`
	Method     string      `json:"method,omitempty"`
	Note       string      `json:"note,omitempty"`
	ReversedID string      `json:"reversed_entry_id,omitempty"`
}

// PayableFacts is the locked current state a command is judged by. A new
// payable has only the supplier and what its expenses say now: how many of them
// cost something, how many are in another payable and their sum.
type PayableFacts struct {
	Supplier             bool
	Found, Taken, Sum    int64
	Owed, Paid, Revision int64
	Cancelled            bool
	FirstDay, Today      string
	Entries              []PayableEntry
}

// Admit decides one command and returns its exact amount, zero for a
// cancellation.
func (f PayableFacts) Admit(in PayableInput) (int64, error) {
	if in.Kind == PayableRecorded {
		return f.admitRecord(in)
	}
	switch {
	case in.Revision != f.Revision || f.Cancelled:
		return 0, review.ErrConflict
	case !noteValid(in.Note) || in.Note == "" && in.Kind != PayablePayment:
		return 0, review.ErrInvalid
	}
	switch in.Kind {
	case PayablePayment:
		amount, ok := advanceAmount(in.Amount)
		if !ok || amount > f.Owed-f.Paid || !payableMethodKnown(in.Method) {
			return 0, review.ErrInvalid
		}
		if err := admitDay(f.FirstDay, in.PaidOn, f.Today); err != nil {
			return 0, err
		}
		return amount, nil
	case PayableReversal:
		return f.admitReversal(in.ReversedID)
	case PayableCancellation:
		if f.Paid != 0 {
			return 0, review.ErrConflict
		}
		return 0, nil
	}
	return 0, review.ErrInvalid
}

func (f PayableFacts) admitRecord(in PayableInput) (int64, error) {
	named := slices.Clone(in.ExpenseIDs)
	slices.Sort(named)
	amount, ok := advanceAmount(in.Amount)
	switch {
	case !ok || amount > maxPayableCentavos, len(named) == 0, len(named) > MaxPayableExpenses, len(slices.Compact(named)) != len(in.ExpenseIDs),
		!noteValid(in.Document), utf8.RuneCountInString(in.Document) > maxDocumentScalars,
		in.DueOn != "" && !dayBetween(firstDueDay, in.DueOn, lastDueDay),
		!f.Supplier, f.Found != int64(len(in.ExpenseIDs)):
		return 0, review.ErrInvalid
	case f.Taken > 0, f.Sum != amount:
		return 0, review.ErrConflict
	}
	return amount, nil
}

func (f PayableFacts) admitReversal(id string) (int64, error) {
	for _, e := range f.Entries {
		if e.ReversedID == id {
			return 0, review.ErrConflict
		}
	}
	for _, e := range f.Entries {
		if e.ID == id && e.Kind == PayablePayment {
			amount, ok := advanceAmount(e.Amount)
			if !ok {
				return 0, ErrUnavailable
			}
			return amount, nil
		}
	}
	return 0, ErrNotFound
}

// payableMethodKnown is not the list of a reimbursement: a supplier is paid by
// bank slip or card and never through the payroll.
func payableMethodKnown(m string) bool {
	switch m {
	case "PIX", "TRANSFER", "BANK_SLIP", "CARD", "CASH", "OTHER":
		return true
	}
	return false
}

// PayableService shares the permission and the lock of the reimbursements
// (B-BR-EMP-828..829).
type PayableService interface {
	ListPayables(context.Context, kernel.OrgScope, organization.CompanyActor, string, PayableFilter) (PayablePage, error)
	ListPayableExpenses(context.Context, kernel.OrgScope, organization.CompanyActor, string, PayableFilter) (PayableExpensePage, error)
	ReadPayable(context.Context, kernel.OrgScope, organization.CompanyActor, string, string) (PayableView, error)
	// RecordPayable appends one entry. A new payable takes the operation as its id.
	RecordPayable(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, PayableInput) (int64, bool, error)
}
