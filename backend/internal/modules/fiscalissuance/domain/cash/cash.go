// Package cash derives Fiscal receivables, payables and compensating entries
// in integer centavos (B-BR-FIS-011 through 013). It never transfers funds.
package cash

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

var (
	ErrInvalid     = errors.New("fiscal cash: invalid command")
	ErrConflict    = errors.New("fiscal cash: conflicting evidence or position")
	ErrUnavailable = errors.New("fiscal cash: inconsistent records")
	// ErrReference is a conflict: the bank transaction has no room for this event.
	ErrReference = fmt.Errorf("fiscal cash: bank transaction already used: %w", ErrConflict)
	digest       = regexp.MustCompile("^[0-9a-f]{64}$")
)

const maxRevision = 1<<53 - 1

// Account is a snapshot of one original posting. Paid already includes all
// compensations. Revision counts the original, any correction and each event.
// Adjustments counts purchase corrections, their reversals and quantity
// returns. Current then replaces Face as the amount owed. CustomerReturns
// means every adjustment was a customer return (B-BR-FIS-131 and 277).
type Account struct {
	Kind                            string
	Face, Paid, Revision, Unmatched int64
	Corrected                       bool
	Adjustments, Current            int64
	CustomerReturns                 bool
	ActiveWriteOffs                 int64
}

type Position struct {
	Due, Balance     int64
	Direction, State string
}

// Event is a normalized fact. Only original flows reserve a digest. Matched
// and Reversed describe the current projection when resolving a stored flow.
type Event struct {
	Kind, Method, Direction string
	Digest                  string `json:"-"`
	Amount                  int64
	Total                   int64 // Of the bank transaction. Set only when larger than the amount.
	Matched, Reversed       bool
	Components              Components
}

// Whole is the full bank transaction behind this event.
func (e Event) Whole() int64 {
	if e.Total == 0 {
		return e.Amount
	}
	return e.Total
}

// Transfer sums the active events that share one bank transaction. The zero
// value is a reference never used or with every event reversed.
type Transfer struct {
	Total, Allocated  int64
	Direction, Method string
}

// Allocate returns the active sum after one more payment or refund. Parts of
// the same transaction agree on its total, method and direction and never
// exceed it (B-BR-FIS-138).
func (t Transfer) Allocate(e Event) (int64, error) {
	if e.Kind != "SETTLE" && e.Kind != "REFUND" || !amountValid(e.Amount) || !amountValid(e.Whole()) || e.Amount > e.Whole() {
		return 0, ErrInvalid
	}
	if t == (Transfer{}) {
		return e.Amount, nil
	}
	if !amountValid(t.Total) || t.Allocated < 1 || t.Allocated > t.Total {
		return 0, ErrUnavailable
	}
	if t.Total != e.Whole() || t.Direction != e.Direction || t.Method != e.Method || e.Amount > t.Total-t.Allocated {
		return 0, ErrReference
	}
	return t.Allocated + e.Amount, nil
}

// Command carries a scoped digest in place of the external reference.
// Original is resolved from the same account under the transaction lock.
type Command struct {
	Kind, Method, Direction, Digest string
	Amount, Revision                int64
	Total                           int64 // Optional, only when the transaction is larger.
	Original                        *Event
}

func (Event) String() string       { return "[private fiscal cash event]" }
func (e Event) GoString() string   { return e.String() }
func (Command) String() string     { return "[private fiscal cash command]" }
func (c Command) GoString() string { return c.String() }

func (a Account) direction() string {
	switch ledger.Kind(a.Kind) {
	case ledger.Sale, ledger.Service, ledger.OpeningReceivable:
		return "IN"
	case ledger.Purchase, ledger.Expense, ledger.OpeningPayable:
		return "OUT"
	}
	return ""
}

func opposite(direction string) string {
	if direction == "IN" {
		return "OUT"
	}
	return "IN"
}

func (a Account) due() int64 {
	if a.Corrected {
		return 0
	}
	if a.Adjustments > 0 {
		return a.Current
	}
	return a.Face
}

// A purchase may have been corrected upwards before a return. Customer
// returns can only lower the original sale price.
func (a Account) ceiling() int64 {
	if a.Adjustments > 0 && ledger.Kind(a.Kind) == ledger.Purchase {
		return ledger.MaxValueCentavos
	}
	return a.Face
}

func (a Account) validAdjustments() bool {
	if a.Adjustments == 0 {
		return a.Current == 0 && !a.CustomerReturns
	}
	if a.CustomerReturns {
		return ledger.Kind(a.Kind) == ledger.Sale && !a.Corrected && a.Current <= a.Face
	}
	return ledger.Kind(a.Kind) == ledger.Purchase
}

func amountValid(n int64) bool { return n >= 1 && n <= ledger.MaxValueCentavos }

func ValidMethod(method string) bool {
	switch method {
	case "PIX", "CASH", "CARD", "TRANSFER", "OTHER":
		return true
	}
	return false
}

// Position keeps the source direction at zero balance. An outstanding
// overpayment changes the direction of the obligation until refunded.
func (a Account) Position() (Position, error) {
	dir := a.direction()
	if dir == "" || !amountValid(a.Face) || a.Paid < 0 || a.Paid > a.ceiling() || a.Revision < 1 || a.Revision > maxRevision ||
		a.Adjustments < 0 || a.Adjustments >= a.Revision || a.Current < 0 || a.Current > ledger.MaxValueCentavos ||
		!a.validAdjustments() {
		return Position{}, ErrUnavailable
	}
	events := a.Revision - 1 - a.Adjustments
	if a.Corrected {
		events--
	}
	// The first cash event must be a settlement. Before a correction
	// each unmatched payment contributes at least one centavo to Paid.
	if a.ActiveWriteOffs < 0 || a.ActiveWriteOffs > 1 || a.ActiveWriteOffs > 0 && (a.Paid == 0 || a.Paid != a.due()) ||
		a.Unmatched < 0 || a.Unmatched > events-a.ActiveWriteOffs || events == 0 && a.Paid > 0 ||
		events == 1 && (a.Paid == 0 || a.Unmatched+a.ActiveWriteOffs != 1) || !a.Corrected && a.Adjustments == 0 && a.Unmatched > a.Paid {
		return Position{}, ErrUnavailable
	}
	due := a.due()
	switch {
	case a.Paid > due:
		return Position{due, a.Paid - due, opposite(dir), "OVERPAID"}, nil
	case due == 0:
		return Position{0, 0, dir, "CANCELLED"}, nil
	case a.Paid == 0:
		return Position{due, due, dir, "OPEN"}, nil
	case a.Paid == due:
		return Position{due, 0, dir, "SETTLED"}, nil
	default:
		return Position{due, due - a.Paid, dir, "PARTIAL"}, nil
	}
}

// Apply returns a single appendable event without mutating its inputs.
// The adapter serializes each account and enforces identity, organization,
// operation replay, reference uniqueness and the reporting period.
func Apply(a Account, c Command) (Event, error) {
	p, err := a.Position()
	if err != nil {
		return Event{}, err
	}
	if c.Revision < 1 || c.Revision > maxRevision {
		return Event{}, ErrInvalid
	}
	// Reserve one increment for this event and another for a possible
	// source correction. Both resulting positions must remain readable.
	if c.Revision != a.Revision || a.Revision > maxRevision-2 {
		return Event{}, ErrConflict
	}
	switch c.Kind {
	case "SETTLE", "REFUND":
		if c.Original != nil || c.Direction != "" || !amountValid(c.Amount) || !ValidMethod(c.Method) || !digest.MatchString(c.Digest) {
			return Event{}, ErrInvalid
		}
		if (c.Kind == "REFUND") != (p.State == "OVERPAID") || c.Amount > p.Balance {
			return Event{}, ErrConflict
		}
		event := Event{Kind: c.Kind, Method: c.Method, Amount: c.Amount, Total: c.Total, Direction: p.Direction, Digest: c.Digest}
		if !amountValid(event.Whole()) || event.Whole() < event.Amount {
			return Event{}, ErrInvalid
		}
		if event.Total == event.Amount {
			event.Total = 0
		}
		return event, nil
	case "MATCH":
		if c.Total != 0 || c.Method != "" || !amountValid(c.Amount) || (c.Direction != "IN" && c.Direction != "OUT") || !digest.MatchString(c.Digest) {
			return Event{}, ErrInvalid
		}
	case "REVERSE":
		if c.Amount != 0 || c.Total != 0 || c.Direction != "" || c.Method != "" || c.Digest != "" {
			return Event{}, ErrInvalid
		}
	default:
		return Event{}, ErrInvalid
	}
	return a.link(c)
}

// A correction or a refund can change the balance and its direction.
// Statement evidence always follows the historical flow being matched.
func (a Account) link(c Command) (Event, error) {
	o := c.Original
	if o != nil && o.Kind == "WRITE_OFF" {
		return a.undoWriteOff(c)
	}
	if c.Kind == "REVERSE" && a.ActiveWriteOffs != 0 {
		return Event{}, ErrConflict
	}
	if o == nil || o.Reversed || (o.Kind != "SETTLE" && o.Kind != "REFUND") {
		return Event{}, ErrConflict
	}
	total := o.Whole()
	principal, err := o.principal()
	if err != nil || !amountValid(o.Amount) || principal > a.ceiling() || !ValidMethod(o.Method) || !digest.MatchString(o.Digest) ||
		!amountValid(total) || total < o.Amount || (o.Direction != "IN" && o.Direction != "OUT") {
		return Event{}, ErrUnavailable
	}
	dir := a.direction()
	if o.Kind == "REFUND" {
		if !a.Corrected && a.Adjustments == 0 {
			return Event{}, ErrConflict
		}
		dir = opposite(dir)
	}
	if dir != o.Direction {
		return Event{}, ErrConflict
	}
	if c.Kind == "MATCH" {
		// The statement line shows the whole transaction, not this part.
		if o.Matched || c.Amount != total || c.Direction != dir || c.Digest != o.Digest {
			return Event{}, ErrConflict
		}
	} else {
		if o.Kind == "SETTLE" && principal > a.Paid || o.Kind == "REFUND" && principal > a.ceiling()-a.Paid {
			return Event{}, ErrConflict
		}
		dir = opposite(dir)
	}
	if !o.Matched && a.Unmatched == 0 {
		return Event{}, ErrUnavailable
	}
	out := Event{Kind: c.Kind, Amount: o.Amount, Direction: dir, Method: o.Method}
	if c.Kind == "REVERSE" {
		out.Components = o.Components
	}
	return out, nil
}
