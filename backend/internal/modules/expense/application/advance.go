package application

import (
	"context"
	"fmt"
	"time"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// AdvanceState is the part of the catalog that a recorded advance can have
// (B-BR-EMP-771).
type AdvanceState string

const (
	AdvancePaid               AdvanceState = "PAID"
	AdvancePartiallyAccounted AdvanceState = "PARTIALLY_ACCOUNTED"
	AdvanceAccounted          AdvanceState = "ACCOUNTED"
	AdvanceCancelled          AdvanceState = "CANCELLED"
)

// StateOfAdvance derives the state from the two amounts and never stores it.
func StateOfAdvance(given, open int64) AdvanceState {
	switch {
	case given == 0:
		return AdvanceCancelled
	case open == 0:
		return AdvanceAccounted
	case open == given:
		return AdvancePaid
	}
	return AdvancePartiallyAccounted
}

type AdvanceKind string

const (
	Given           AdvanceKind = "GIVEN"
	Settlement      AdvanceKind = "SETTLEMENT"
	Returned        AdvanceKind = "RETURN"
	AdvanceReversal AdvanceKind = "REVERSAL"
)

type Advance struct {
	ID           string       `json:"advance_id"`
	EmployeeID   string       `json:"employee_id"`
	EmployeeName string       `json:"employee_name"`
	GivenOn      string       `json:"given_on"`
	State        AdvanceState `json:"state"`
	Revision     int64        `json:"revision"`
	Given        string       `json:"given_centavos"`
	Settled      string       `json:"settled_centavos"`
	Returned     string       `json:"returned_centavos"`
	Open         string       `json:"open_centavos"`
	EmployeeOpen string       `json:"employee_open_centavos"`
	// Entries stays out of the finance list.
	Entries []AdvanceEntry `json:"entries,omitempty"`
}

// AdvanceEntry is one movement. Part is what it changes: the reversal of a
// return changes the returned part. The cost is the one a settlement paid.
type AdvanceEntry struct {
	ID           string      `json:"entry_id"`
	Kind         AdvanceKind `json:"kind"`
	Part         AdvanceKind `json:"part"`
	Amount       string      `json:"amount_centavos"`
	HappenedOn   string      `json:"happened_on"`
	Method       string      `json:"method,omitempty"`
	Note         string      `json:"note"`
	ReversedID   string      `json:"reversed_entry_id,omitempty"`
	ExpenseID    string      `json:"expense_id,omitempty"`
	Category     string      `json:"category,omitempty"`
	ReportingDay string      `json:"reporting_day,omitempty"`
	RecordedAt   string      `json:"recorded_at"`
}

// AdvanceCost is an approved cost that the company still owes to the employee.
type AdvanceCost struct {
	ExpenseID    string `json:"expense_id"`
	Category     string `json:"category"`
	ReportingDay string `json:"reporting_day"`
	Remaining    string `json:"remaining_centavos"`
	Revision     int64  `json:"revision"`
}

// AdvanceView is one advance and the costs it can settle, at most MaxAdvanceCosts.
type AdvanceProposal struct {
	ID              string `json:"proposal_id"`
	ExpenseID       string `json:"expense_id"`
	Amount          string `json:"amount_centavos"`
	ExpenseRevision int64  `json:"expense_revision"`
	AdvanceRevision int64  `json:"advance_revision"`
	State           string `json:"state"`
}
type AdvanceView struct {
	Advance
	Proposals []AdvanceProposal `json:"proposals,omitempty"`
	Costs     []AdvanceCost     `json:"costs"`
	MoreCosts bool              `json:"more_costs"`
}

const MaxAdvanceCosts = 100

type AdvancePage struct {
	Items        []Advance
	OpenRecords  int64
	OpenCentavos string
	NextID       string
}

// AdvanceInput is one command. A settlement names the cost and the revision of
// its reimbursement; a reversal names the entry it undoes.
type AdvanceInput struct {
	ProposalID      string      `json:"proposal_id,omitempty"`
	Kind            AdvanceKind `json:"kind"`
	Revision        int64       `json:"revision,omitempty"`
	EmployeeID      string      `json:"employee_id,omitempty"`
	Amount          string      `json:"amount_centavos,omitempty"`
	Day             string      `json:"day,omitempty"`
	Method          string      `json:"method,omitempty"`
	Note            string      `json:"note,omitempty"`
	ExpenseID       string      `json:"expense_id,omitempty"`
	ExpenseRevision int64       `json:"expense_revision,omitempty"`
	ReversedID      string      `json:"reversed_entry_id,omitempty"`
}

// AdvanceFacts is the locked current state a new entry is judged by. The first
// entry of an advance has only the people and the day.
type AdvanceFacts struct {
	Given, Open, Revision int64
	GivenOn, Today        string
	Own, Active           bool
	Entries               []AdvanceEntry
}

// firstAdvanceDay is the earliest day the ledger stores: older ones are typing
// mistakes.
const firstAdvanceDay = "2000-01-01"

// Admit decides one entry and returns its exact amount. The order is the one of
// a reimbursement: beneficiary, revision, then the entry itself. What the cost
// still owes to the employee is judged by its own facts (B-BR-EMP-772).
func (f AdvanceFacts) Admit(in AdvanceInput) (int64, error) {
	switch {
	case f.Own:
		return 0, review.ErrSelfApproval
	case in.Revision != f.Revision:
		return 0, review.ErrConflict
	case !noteValid(in.Note) || in.Note == "" && (in.Kind == Given || in.Kind == AdvanceReversal):
		return 0, review.ErrInvalid
	}
	switch in.Kind {
	case Given:
		amount, ok := advanceAmount(in.Amount)
		if !ok || !f.Active || !methodKnown(in.Method) {
			return 0, review.ErrInvalid
		}
		if err := admitDay(firstAdvanceDay, in.Day, f.Today); err != nil {
			return 0, err
		}
		return amount, nil
	case Settlement:
		amount, ok := advanceAmount(in.Amount)
		if !ok || amount > f.Open || in.ExpenseID == "" {
			return 0, review.ErrInvalid
		}
		return amount, nil
	case Returned:
		amount, ok := advanceAmount(in.Amount)
		if !ok || amount > f.Open || !methodKnown(in.Method) {
			return 0, review.ErrInvalid
		}
		if err := admitDay(f.GivenOn, in.Day, f.Today); err != nil {
			return 0, err
		}
		return amount, nil
	case AdvanceReversal:
		undone, ok := f.Entry(in.ReversedID)
		if !ok || undone.Kind == AdvanceReversal {
			return 0, ErrNotFound
		}
		for _, e := range f.Entries {
			if e.ReversedID == undone.ID {
				return 0, review.ErrConflict
			}
		}
		if undone.Kind == Given && f.Open != f.Given {
			return 0, review.ErrConflict
		}
		amount, ok := advanceAmount(undone.Amount)
		if !ok {
			return 0, ErrUnavailable
		}
		return amount, nil
	}
	return 0, review.ErrInvalid
}

// Entry finds one movement of the advance.
func (f AdvanceFacts) Entry(id string) (AdvanceEntry, bool) {
	for _, e := range f.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return AdvanceEntry{}, false
}

func advanceAmount(raw string) (int64, bool) {
	amounts, err := expense.NewAmounts(&raw, &raw)
	if err != nil {
		return 0, false
	}
	return amounts.CompanyCentavos(), amounts.CompanyCentavos() > 0
}

// A day outside its limits is refused by name, so that the person corrects it
// and not the rest of the entry (B-BR-EMP-846). Both are ErrInvalid.
var (
	ErrDayAfterToday = fmt.Errorf("%w: day after today", review.ErrInvalid)
	ErrDayTooEarly   = fmt.Errorf("%w: day before its record", review.ErrInvalid)
)

// admitDay judges the day of money that already changed hands. Today is the day
// of the company, in its own time zone.
func admitDay(first, day, today string) error {
	switch {
	case dayBetween(first, day, today):
		return nil
	case !dayBetween(day, day, day):
		return review.ErrInvalid
	case day > today:
		return ErrDayAfterToday
	}
	return ErrDayTooEarly
}

// dayBetween reports a real calendar day inside both limits. Canonical days of
// the supported years compare in text order.
func dayBetween(first, day, last string) bool {
	t, err := time.Parse(time.DateOnly, day)
	return err == nil && t.Format(time.DateOnly) == day && day >= first && day <= last
}

// AdvanceService shares the actions of the reimbursements: the permissions, the
// lock and the people are the same (B-BR-EMP-776..778).
type AdvanceService interface {
	ReadOwnAdvance(context.Context, kernel.OrgScope, organization.CompanyActor, string, string) (AdvanceView, error)
	SubmitAdvanceProposal(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, AdvanceInput, bool) (bool, error)
	ListAdvances(context.Context, kernel.OrgScope, organization.CompanyActor, string, ReimbursementAction, ReviewFilter) (AdvancePage, error)
	ReadAdvance(context.Context, kernel.OrgScope, organization.CompanyActor, string, string) (AdvanceView, error)
	// RecordAdvance appends one entry. A new advance takes the operation as its id.
	RecordAdvance(context.Context, kernel.OrgScope, organization.CompanyActor, string, string, string, AdvanceInput) (int64, bool, error)
}
