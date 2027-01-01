// Package application defines the private Fiscal workspace. Issuance is a
// separate workflow and never a side effect of a posting or subscription.
package application

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

var (
	ErrPeriodLocked = errors.New("fiscal: period locked")
	ErrInvalid      = errors.New("fiscal: invalid request")
	ErrConflict     = errors.New("fiscal: conflicting operation")
	ErrUnavailable  = errors.New("fiscal: unavailable")
	ErrMissing      = errors.New("fiscal: record not found")
	// ErrUnit is a conflict: the item has a live movement or a balance in another unit.
	ErrUnit = fmt.Errorf("fiscal: item uses another unit: %w", ErrConflict)
	// ErrAfterToday and ErrTooEarly refuse the day of a fact.
	ErrAfterToday = errors.New("fiscal: day after today in the company")
	ErrTooEarly   = errors.New("fiscal: day before its source record")
	// ErrCashDenied names the finance permission on a ledger command.
	ErrCashDenied = errors.New("fiscal: cash authority required")
	// ErrOpening is a conflict: an opening comes before every live movement of
	// the item, and the company has one opening cash balance.
	ErrOpening = fmt.Errorf("fiscal: opening already has records: %w", ErrConflict)
	// ErrDraftReserved is a conflict: a numbered job already uses the draft.
	ErrDraftReserved = fmt.Errorf("fiscal: draft already reserved: %w", ErrConflict)
	code             = regexp.MustCompile("^[A-Z0-9][A-Z0-9_.-]{0,39}$")
)

func Policy(write bool) access.Policy {
	p := access.Policy{Permission: "fiscal.ledger.manage", Capability: "organizations", Effect: access.Read}
	if write {
		p.Effect, p.Fresh = access.OperationalWrite, true
	}
	return p
}

// LookupPolicy finishes the lookup of a document that was already sent
// (B-BR-FIS-243). It creates nothing, so a suspended or read-only company
// keeps it.
func LookupPolicy() access.Policy {
	p := Policy(true)
	p.Effect = access.ReduceAccess
	return p
}

// ErasePolicy lets a company answer a person who asks for erasure also after
// its plan ended or while it is suspended (B-BR-FIS-236).
func ErasePolicy() access.Policy { return LookupPolicy() }

type Input struct {
	Document         *Order      `json:"document,omitempty"`
	Kind             ledger.Kind `json:"kind"`
	SKU              string      `json:"sku,omitempty"`
	Unit             string      `json:"unit,omitempty"`
	Quantity         *int64      `json:"quantity_milli,omitempty"`
	Amount           *int64      `json:"amount_centavos,omitempty"`
	OriginalID       string      `json:"original_id,omitempty"`
	ExpectedRevision *int64      `json:"expected_revision,omitempty"`
	ExpenseCategory  string      `json:"expense_category,omitempty"`
	CorrectsID       string      `json:"corrects_id,omitempty"`
	QuantityDelta    *int64      `json:"quantity_delta_milli,omitempty"`
	ValueDelta       *int64      `json:"value_delta_centavos,omitempty"`
	OccurredOn       string      `json:"occurred_on,omitempty"`
	// The purchase state the differences of a correction start from. Older
	// clients omit both, and their receipts keep the same digest.
	AcquiredQuantity *int64 `json:"expected_acquired_quantity_milli,omitempty"`
	AcquiredValue    *int64 `json:"expected_acquired_value_centavos,omitempty"`
	// Establishment is optional while the company has one (B-BR-FIS-202).
	// Destination is the other side of a transfer.
	EstablishmentID string `json:"establishment_id,omitempty"`
	DestinationID   string `json:"destination_id,omitempty"`
}

// validDay accepts an omitted day or one real calendar day (B-BR-FIS-145).
func validDay(day string) bool {
	if day == "" {
		return true
	}
	parsed, err := time.Parse(time.DateOnly, day)
	return err == nil && parsed.Format(time.DateOnly) == day
}

// CheckOccurrence bounds a declared day by the record it depends on and by
// today in the company. All three are written as YYYY-MM-DD.
func CheckOccurrence(occurred, floor, today string) error {
	if occurred > today {
		return ErrAfterToday
	}
	if occurred < max(floor, "2000-01-01") {
		return ErrTooEarly
	}
	return nil
}

// A purchase that accepts a correction has a positive quantity and value.
func (i Input) validReviewed() bool {
	if i.AcquiredQuantity == nil || i.AcquiredValue == nil {
		return i.AcquiredQuantity == nil && i.AcquiredValue == nil
	}
	return *i.AcquiredQuantity > 0 && *i.AcquiredQuantity <= ledger.MaxQuantityMilli && *i.AcquiredValue > 0 && *i.AcquiredValue <= ledger.MaxValueCentavos
}

// Reviewed reports whether the purchase is still in the state the operator
// saw. A client that sent no state is only bound by the stock revision.
func (i Input) Reviewed(quantity, value int64) bool {
	return i.AcquiredQuantity == nil || i.AcquiredValue == nil || *i.AcquiredQuantity == quantity && *i.AcquiredValue == value
}

// A correction names its purchase and both signed differences, even when one
// is zero, and the stock revision they were reviewed against (B-BR-FIS-130).
func (i Input) validCorrection() bool {
	return i.validReviewed() && i.Kind == ledger.Correction && audit.ValidID(i.CorrectsID) && i.QuantityDelta != nil && i.ValueDelta != nil &&
		i.ExpectedRevision != nil && *i.ExpectedRevision > 0 && *i.ExpectedRevision < 1<<53 &&
		i.SKU == "" && i.Unit == "" && i.Quantity == nil && i.Amount == nil && i.OriginalID == "" && i.ExpenseCategory == ""
}

// A transfer names both sides and the reviewed revision of the origin. The
// unit is the one the origin already has (B-BR-FIS-205).
func (i Input) validTransfer() bool {
	return i.Kind == ledger.Transfer && i.EstablishmentID != "" && i.DestinationID != "" && i.DestinationID != i.EstablishmentID &&
		code.MatchString(i.SKU) && i.Quantity != nil && *i.Quantity > 0 && *i.Quantity <= ledger.MaxQuantityMilli &&
		i.ExpectedRevision != nil && *i.ExpectedRevision > 0 && *i.ExpectedRevision < 1<<53 &&
		i.Unit == "" && i.Amount == nil && i.OriginalID == "" && i.ExpenseCategory == "" &&
		i.CorrectsID == "" && i.QuantityDelta == nil && i.ValueDelta == nil && i.AcquiredQuantity == nil && i.AcquiredValue == nil
}

// Opens reports new business, which a withdrawn establishment refuses.
func (i Input) Opens() bool {
	switch i.Kind {
	case ledger.Purchase, ledger.Sale, ledger.Service, ledger.Expense, ledger.Opening,
		ledger.OpeningReceivable, ledger.OpeningPayable, ledger.OpeningCash:
		return true
	default:
		return false
	}
}

func (i Input) Valid() bool {
	if !validDay(i.OccurredOn) || !ValidEstablishment(i.EstablishmentID, false) || !ValidEstablishment(i.DestinationID, false) {
		return false
	}
	if i.Document != nil || i.Kind == Commercial {
		if i.Document == nil || i.Kind != Commercial || i != (Input{Kind: Commercial, Document: i.Document, OccurredOn: i.OccurredOn, EstablishmentID: i.EstablishmentID}) {
			return false
		}
		_, _, err := i.Document.Allocate()
		return err == nil
	}
	if i.Kind == ledger.Transfer || i.DestinationID != "" {
		return i.validTransfer()
	}
	if i.Kind.QuantityReturn() {
		return audit.ValidID(i.CorrectsID) && i.Quantity != nil && *i.Quantity > 0 && *i.Quantity <= ledger.MaxQuantityMilli &&
			i.ExpectedRevision != nil && *i.ExpectedRevision > 0 && *i.ExpectedRevision < 1<<53 &&
			i.Unit == "" && i.SKU == "" && i.OriginalID == "" && i.Amount == nil && i.ExpenseCategory == "" &&
			i.QuantityDelta == nil && i.ValueDelta == nil && i.AcquiredQuantity == nil && i.AcquiredValue == nil
	}
	if i.Kind == ledger.Correction || i.CorrectsID != "" || i.QuantityDelta != nil || i.ValueDelta != nil || i.AcquiredQuantity != nil || i.AcquiredValue != nil {
		return i.validCorrection()
	}
	if i.ExpenseCategory != "" && (i.Kind != ledger.Expense || !expenseCategory(i.ExpenseCategory)) {
		return false
	}
	if i.Kind != ledger.Count && i.ExpectedRevision != nil {
		return false
	}
	stock := code.MatchString(i.SKU) && (i.Unit == "UN" || i.Unit == "KG" || i.Unit == "L" || i.Unit == "M") && i.Quantity != nil && i.OriginalID == ""
	empty := i.SKU == "" && i.Unit == "" && i.Quantity == nil
	switch i.Kind {
	case ledger.Purchase, ledger.Sale, ledger.Opening:
		return stock && i.Amount != nil
	case ledger.Withdrawal:
		return stock && i.Amount == nil
	case ledger.Count:
		return stock && i.ExpectedRevision != nil && *i.ExpectedRevision >= 0 && *i.ExpectedRevision < 1<<53
	case ledger.Reversal, ledger.Return:
		return empty && i.Amount == nil && audit.ValidID(i.OriginalID)
	case ledger.Expense, ledger.Service, ledger.OpeningReceivable, ledger.OpeningPayable, ledger.OpeningCash:
		return empty && i.Amount != nil && i.OriginalID == ""
	default:
		return false
	}
}

type Prepare struct {
	SaleID string `json:"sale_id"`
	Model  string `json:"model"`
	// ReplacesID names the current draft of the sale (B-BR-FIS-133).
	ReplacesID string `json:"replaces_id,omitempty"`
}

func (in Prepare) Valid() bool {
	return audit.ValidID(in.SaleID) && (in.Model == "55" || in.Model == "65" || in.Model == "NFSE" && in.ReplacesID == "") &&
		(in.ReplacesID == "" || audit.ValidID(in.ReplacesID))
}

type Item struct {
	Revision int64  `json:"revision"`
	SKU      string `json:"sku"`
	Unit     string `json:"unit"`
	Quantity int64  `json:"quantity_milli"`
	Value    int64  `json:"value_centavos"`
}
type Entry struct {
	DocumentID      string      `json:"document_id,omitempty"`
	LineNumber      int32       `json:"line_number,omitempty"`
	ExpenseCategory string      `json:"expense_category,omitempty"`
	Returned        bool        `json:"returned,omitempty"`
	Corrected       bool        `json:"corrected,omitempty"`
	DraftModel      string      `json:"draft_model,omitempty"`
	ID              string      `json:"operation_id"`
	SKU             string      `json:"sku"`
	Unit            string      `json:"unit"`
	Kind            ledger.Kind `json:"kind"`
	Quantity        int64       `json:"quantity_delta_milli"`
	Value           int64       `json:"value_delta_centavos"`
	Revenue         int64       `json:"revenue_centavos"`
	Cost            int64       `json:"cost_centavos"`
	Expense         int64       `json:"expense_centavos"`
	Adjustment      int64       `json:"adjustment_centavos"`
	Opening         int64       `json:"opening_centavos,omitempty"`
	At              time.Time   `json:"recorded_at"`
	OccurredOn      string      `json:"occurred_on,omitempty"`
	OriginalID      string      `json:"original_id"`
	TransferID      string      `json:"transfer_id,omitempty"`
	CorrectsID      string      `json:"corrects_id,omitempty"`
	// Remaining quantity and face after a correction or a quantity return.
	AcquiredQuantity *int64 `json:"acquired_quantity_milli,omitempty"`
	AcquiredValue    *int64 `json:"acquired_value_centavos,omitempty"`
}
type Draft struct {
	DocumentID string `json:"document_id,omitempty"`
	ID         string `json:"operation_id"`
	Prepare
	At time.Time `json:"recorded_at"`
}
type Status struct {
	TermStart int64 `json:"-"`
	TermEnd   int64 `json:"-"`
	// AccessEnd is the exact second when paid access stops. It is after
	// TermEnd only during the renewal grace.
	AccessEnd         int64  `json:"-"`
	State             string `json:"state"`
	Plan              string `json:"plan"`
	Sales             bool   `json:"sales"`
	Portal            string `json:"portal_url"`
	ResumeOperationID string `json:"resume_operation_id,omitempty"`
	CanWrite          bool   `json:"can_write"`
}
type Overview struct {
	Next    Position `json:"-"`
	Cursor  string   `json:"next_cursor"`
	Items   []Item   `json:"items"`
	Entries []Entry  `json:"entries"`
	Drafts  []Draft  `json:"drafts"`
	Billing Status   `json:"billing"`
	More    bool     `json:"more"`
}
type Principal struct {
	Scope  kernel.OrgScope
	Actor  org.CompanyActor
	Member string
}
type Workspace interface {
	EstablishmentWorkspace
	StatementWorkspace
	PreviewGoods(context.Context, Principal, GoodsPreviewRequest) (GoodsPreview, error)
	ProductWorkspace
	CodeWorkspace
	PartyWorkspace
	DraftReviewer
	ClientWorkspace
	JournalViewer
	Operations
	Checkout(context.Context, Principal, string, string) (string, error)
}
type Operations interface {
	OperationStatus(context.Context, Principal, string) (OperationStatus, error)
	StockRead(context.Context, Principal, StockLookup) (Item, error)
	StockHistory(context.Context, Principal, StockQuery) (StockHistory, error)
	ScheduleWorkspace
	CashWorkspace
	Read(context.Context, Principal, string, Position) (Overview, error)
	Report(context.Context, Principal, ReportQuery) (Report, error)
	Post(context.Context, Principal, string, Input) (bool, error)
	PrepareDraft(context.Context, Principal, string, Prepare) (bool, error)
}
type Authority interface {
	ClientAuthority
	SiteAuthority
	CheckFiscalTx(context.Context, pgx.Tx, Principal, access.Policy) error
}

// ProcessAuthority admits an operator process in place of a browser session
// (B-BR-FIS-242). CheckFiscalTx must then prove every right of the named
// account again. The serving application never installs one.
type ProcessAuthority interface {
	Authority
	// AdmitsProcess refuses an actor that carries a session.
	AdmitsProcess(org.CompanyActor) bool
}
type Audit interface {
	RecordChangeTx(context.Context, pgx.Tx, kernel.OrgScope, audit.Event, func(context.Context, pgx.Tx) error) (bool, error)
}
type Billing interface {
	OverviewTx(context.Context, pgx.Tx, Principal) (Status, error)
	StatusTx(context.Context, pgx.Tx, kernel.OrgScope) (Status, error)
	CheckoutTx(context.Context, pgx.Tx, Principal, string, string, bool) (string, error)
}

// Position is authenticated and bound to the active membership by the HTTP
// gateway. Each stream advances independently at a common journal watermark.
type Position struct {
	AsOf                               time.Time
	SKU                                string
	BeforeEntry                        time.Time
	EntryID                            string
	BeforeDraft                        time.Time
	DraftID                            string
	ItemsDone, EntriesDone, DraftsDone bool
}
type ReportQuery struct {
	Month           string `json:"month"`
	IncludeExpenses bool   `json:"include_expenses,omitempty"`
	EstablishmentID string `json:"establishment_id,omitempty"`
}
type Report struct {
	ExpenseBreakdown []ExpenseRow `json:"expense_breakdown,omitzero"`
	Month            string       `json:"month"`
	Revenue          string       `json:"revenue_centavos"`
	Cost             string       `json:"cost_centavos"`
	Expense          string       `json:"expense_centavos"`
	Adjustment       string       `json:"adjustment_centavos"`
	Result           string       `json:"result_centavos"`
	Entries          int64        `json:"entries"`
	Sales            int64        `json:"sales"`
	OpenDrafts       int64        `json:"open_drafts"`
}
