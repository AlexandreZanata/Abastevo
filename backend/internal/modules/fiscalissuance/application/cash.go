package application

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

// CashPolicy is the finance authority applied to supplier payments and
// reimbursements. The transaction also checks the Fiscal permission.
func CashPolicy(write bool) access.Policy {
	p := access.Policy{Permission: "fin.payment.record", Capability: "organizations", Effect: access.Read}
	if write {
		p.Fresh, p.Effect = true, access.ConfigurationWrite
	}
	return p
}

type Allocation struct {
	EntryID  string `json:"entry_id"`
	Revision int64  `json:"revision"`
	cash.Components
}

type CashInput struct {
	EstablishmentID string       `json:"establishment_id,omitempty"`
	Allocations     []Allocation `json:"allocations,omitempty"`
	WriteOffReason  string       `json:"write_off_reason,omitempty"`
	EntryID         string       `json:"entry_id"`
	Kind            string       `json:"kind"`
	OriginalID      string       `json:"original_id,omitempty"`
	Method          string       `json:"method,omitempty"`
	Reference       string       `json:"reference,omitempty"`
	Direction       string       `json:"direction,omitempty"`
	Amount          *int64       `json:"amount_centavos,omitempty"`
	// Transaction is the full bank amount when this event is only a part of it.
	Transaction *int64 `json:"transaction_centavos,omitempty"`
	OccurredOn  string `json:"occurred_on,omitempty"`
}

func (CashInput) String() string     { return "[private fiscal cash entry]" }
func (c CashInput) GoString() string { return c.String() }

var cashReference = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{5,63}$`)

func (c CashInput) validSettlement() bool {
	if !validDay(c.OccurredOn) || !ValidEstablishment(c.EstablishmentID, false) || c.OriginalID != "" || c.Transaction != nil ||
		c.Amount == nil || *c.Amount < 1 || *c.Amount > 1_000_000_000_000 {
		return false
	}
	if c.Kind == "WRITE_OFF" {
		return audit.ValidID(c.EntryID) && c.Allocations == nil && c.Direction == "" && c.Reference == "" && c.Method == "" &&
			(c.WriteOffReason == "UNCOLLECTIBLE" || c.WriteOffReason == "FORGIVEN")
	}
	if c.EntryID != "" || c.WriteOffReason != "" || !cashReference.MatchString(c.Reference) || !cash.ValidMethod(c.Method) ||
		len(c.Allocations) == 0 || len(c.Allocations) > cash.StatementLimit {
		return false
	}
	left := *c.Amount
	seen := make(map[string]bool, len(c.Allocations))
	for _, v := range c.Allocations {
		amount, err := v.Bank(c.Direction)
		if err != nil || amount > left || !audit.ValidID(v.EntryID) || seen[v.EntryID] || v.Revision < 1 || v.Revision >= 1<<53 {
			return false
		}
		seen[v.EntryID] = true
		left -= amount
	}
	return left == 0
}

func (c CashInput) Valid() bool {
	if c.Kind == "ALLOCATE" || c.Kind == "WRITE_OFF" {
		return c.validSettlement()
	}
	if c.EstablishmentID != "" || c.Allocations != nil || c.WriteOffReason != "" {
		return false
	}
	if !audit.ValidID(c.EntryID) || !validDay(c.OccurredOn) || c.Kind == "MATCH" && c.OccurredOn != "" {
		return false
	}
	if c.Transaction != nil && (c.Kind != "SETTLE" && c.Kind != "REFUND" || c.Amount == nil || *c.Transaction < *c.Amount || *c.Transaction > 1000000000000) {
		return false
	}
	if c.Kind == "REVERSE" {
		return audit.ValidID(c.OriginalID) && c.Method == "" && c.Direction == "" && c.Reference == "" && c.Amount == nil
	}
	if c.Amount == nil || *c.Amount <= 0 || *c.Amount > 1000000000000 || !cashReference.MatchString(c.Reference) {
		return false
	}
	if c.Kind == "MATCH" {
		return audit.ValidID(c.OriginalID) && c.Method == "" && (c.Direction == "IN" || c.Direction == "OUT")
	}
	if c.Kind != "SETTLE" && c.Kind != "REFUND" || c.OriginalID != "" || c.Direction != "" {
		return false
	}
	return cash.ValidMethod(c.Method)
}

type CashItem struct {
	EntryID   string    `json:"entry_id"`
	Kind      string    `json:"kind"`
	SKU       string    `json:"sku"`
	At        time.Time `json:"recorded_at"`
	Face      int64     `json:"face_centavos"`
	Due       int64     `json:"due_centavos"`
	Paid      int64     `json:"paid_centavos"`
	Balance   int64     `json:"balance_centavos"`
	Direction string    `json:"direction"`
	State     string    `json:"state"`
	Revision  int64     `json:"revision"`
	Unmatched int64     `json:"unmatched"`
	Returned  bool      `json:"returned,omitempty"`
	// OccurredOn is the declared day of the source, when it has one.
	OccurredOn string `json:"occurred_on,omitempty"`
}

type CashEvent struct {
	*cash.Components
	ID         string    `json:"operation_id"`
	Kind       string    `json:"kind"`
	OriginalID string    `json:"original_id"`
	Amount     int64     `json:"amount_centavos"`
	Direction  string    `json:"direction"`
	Method     string    `json:"method"`
	At         time.Time `json:"recorded_at"`
	Matched    bool      `json:"matched"`
	Reversed   bool      `json:"reversed"`
	// Transaction is set only on a part of a larger bank transaction.
	Transaction int64  `json:"transaction_centavos,omitempty"`
	OccurredOn  string `json:"occurred_on,omitempty"`
}

// CashTotals is carried in the authenticated position so page two and
// later do not rescan all transaction history under the company lock.
type CashTotals struct {
	FinancialIncome  string `json:"financial_income_centavos,omitempty"`
	FinancialExpense string `json:"financial_expense_centavos,omitempty"`
	Receivable       string `json:"receivable_centavos"`
	Payable          string `json:"payable_centavos"`
	Inflow           string `json:"inflow_centavos"`
	Outflow          string `json:"outflow_centavos"`
	Net              string `json:"net_centavos"`
	Unmatched        int64  `json:"unmatched"`
	// Balance needs an opening cash, so it is absent without one.
	Balance *CashBalance `json:"balance,omitempty"`
}

// CashBalance adds the flows after the opening, up to the end of the month.
type CashBalance struct {
	EntryID string `json:"entry_id"`
	Day     string `json:"opening_day"`
	Opening int64  `json:"opening_centavos"`
	Closing string `json:"closing_centavos"`
}

type CashPosition struct {
	Totals       CashTotals
	AsOf, Before time.Time
	BeforeDay    string
	ID           string
	Revision     int64
}

// A cursor holds 512 characters, which the names of the totals alone would
// fill. So the position is written as a list of values, in this order.
func (p *CashPosition) values(b *CashBalance) []any {
	t := &p.Totals
	return []any{&p.AsOf, &p.Before, &p.BeforeDay, &p.ID, &p.Revision, &t.FinancialIncome, &t.FinancialExpense, &t.Receivable, &t.Payable,
		&t.Inflow, &t.Outflow, &t.Net, &t.Unmatched, &b.EntryID, &b.Day, &b.Opening, &b.Closing}
}

func (p CashPosition) MarshalJSON() ([]byte, error) {
	b := p.Totals.Balance
	if b == nil {
		b = new(CashBalance)
	}
	return json.Marshal(p.values(b))
}

func (p *CashPosition) UnmarshalJSON(raw []byte) error {
	var b CashBalance
	values := p.values(&b)
	want := len(values)
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if len(values) != want {
		return ErrInvalid
	}
	if p.Totals.Balance = nil; b != (CashBalance{}) {
		p.Totals.Balance = &b
	}
	return nil
}

type CashPage struct {
	Cursor string       `json:"next_cursor"`
	More   bool         `json:"more"`
	Next   CashPosition `json:"-"`
}

type CashOverview struct {
	CashPage
	Month string     `json:"month"`
	Items []CashItem `json:"items"`
	CashTotals
	// Balances replaces the single balance on the first page of the company.
	Balances *CashBalances `json:"balances,omitempty"`
}

// CashBalances lists each establishment that has an opening and adds them.
type CashBalances struct {
	Items []EstablishmentBalance `json:"items"`
	Total string                 `json:"closing_centavos"`
}

type EstablishmentBalance struct {
	EstablishmentID string `json:"establishment_id"`
	CashBalance
}

// CashQuery selects one origin month of one establishment or the company.
type CashQuery struct {
	Month           string `json:"month"`
	EstablishmentID string `json:"establishment_id,omitempty"`
}

type CashHistory struct {
	CashPage
	Item   CashItem    `json:"item"`
	Events []CashEvent `json:"events"`
}

type CashWorkspace interface {
	CashMovements(context.Context, Principal, MovementFilter, CashPosition) (CashMovements, error)
	CashRead(context.Context, Principal, CashQuery, CashPosition) (CashOverview, error)
	CashHistory(context.Context, Principal, string, CashPosition) (CashHistory, error)
	RecordCash(context.Context, Principal, string, int64, CashInput) (bool, error)
}
