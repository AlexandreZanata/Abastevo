// Package ledger calculates merchandise movements and their operating effects
// for a single authorized stock pool (B-BR-FIS-LED-001 through 004).
package ledger

import "errors"

var (
	ErrInvalid           = errors.New("fiscal ledger: invalid posting")
	ErrInsufficientStock = errors.New("fiscal ledger: insufficient stock")
	ErrStale             = errors.New("fiscal ledger: balance changed since original posting")
)

// The financial-v1 bounds in BR-MONEY-010 also apply to resulting balances.
const (
	MaxQuantityMilli = 1_000_000_000
	MaxValueCentavos = 1_000_000_000_000
)

type Kind string

const (
	Purchase   Kind = "PURCHASE"
	Sale       Kind = "SALE"
	Service    Kind = "SERVICE"
	Withdrawal Kind = "WITHDRAWAL"
	Count      Kind = "COUNT"
	Expense    Kind = "EXPENSE"
	Return     Kind = "RETURN"
	Reversal   Kind = "REVERSAL"
	Correction Kind = "CORRECTION"
	// Transfer is one side of a move between two pools. Only Move creates it.
	Transfer Kind = "TRANSFER"
	// Openings describe what existed before the first use of the ledger.
	Opening           Kind = "OPENING"
	OpeningReceivable Kind = "OPENING_RECEIVABLE"
	OpeningPayable    Kind = "OPENING_PAYABLE"
	OpeningCash       Kind = "OPENING_CASH"
)

// Direct reports a posting with an amount and no merchandise.
func (k Kind) Direct() bool { return k == Expense || k == Service || k.openingAmount() }

func (k Kind) openingAmount() bool {
	return k == OpeningReceivable || k == OpeningPayable || k == OpeningCash
}

type Balance struct {
	QuantityMilli int64
	ValueCentavos int64
}

func (b Balance) valid() bool {
	return b.QuantityMilli >= 0 && b.QuantityMilli <= MaxQuantityMilli &&
		b.ValueCentavos >= 0 && b.ValueCentavos <= MaxValueCentavos &&
		(b.QuantityMilli > 0 || b.ValueCentavos == 0)
}

// Command holds the actual total and quantity. Count uses an absolute
// measurement and only the surplus value. Corrections take Original alone,
// resolved from the immutable journal by the caller. Correction takes signed
// differences and Acquired, the purchase as it stands after any earlier
// correction. A reversal also takes Acquired while one remains active.
type Command struct {
	Kind           Kind
	QuantityMilli  int64
	AmountCentavos int64
	Original       *Posting
	Acquired       *Balance
}

// Posting records signed effects. Cost is COGS, Expense covers withdrawals
// and direct expenses, and Adjustment keeps count and purchase variances
// separate. Corrections, their reversals and quantity returns carry acquired states.
type Posting struct {
	Kind               Kind
	Before, After      Balance
	QuantityDeltaMilli int64
	ValueDeltaCentavos int64
	RevenueCentavos    int64
	CostCentavos       int64
	ExpenseCentavos    int64
	AdjustmentCentavos int64
	OpeningCentavos    int64
	AcquiredBefore     Balance
	AcquiredAfter      Balance
}

// Apply returns no posting on failure. Its caller must serialize the pool,
// verify ownership and prevent duplicate operations and corrections.
func Apply(before Balance, c Command) (Posting, error) {
	q, amount := c.QuantityMilli, c.AmountCentavos
	if !before.valid() || q < -MaxQuantityMilli || q > MaxQuantityMilli || amount < -MaxValueCentavos || amount > MaxValueCentavos ||
		(q < 0 || amount < 0) && c.Kind != Correction || c.Acquired != nil && c.Kind != Correction && c.Kind != Reversal ||
		(c.Original != nil) != (c.Kind == Return || c.Kind == Reversal) {
		return Posting{}, ErrInvalid
	}
	p := Posting{Kind: c.Kind, Before: before}
	switch c.Kind {
	case Correction:
		if err := p.correct(c.Acquired, q, amount); err != nil {
			return Posting{}, err
		}
	case Purchase, Opening:
		if q == 0 || amount == 0 || c.Kind == Opening && before != (Balance{}) {
			return Posting{}, ErrInvalid
		}
		p.QuantityDeltaMilli, p.ValueDeltaCentavos = q, amount
	case Sale, Withdrawal:
		if q == 0 || (c.Kind == Sale) != (amount > 0) {
			return Posting{}, ErrInvalid
		}
		if q > before.QuantityMilli {
			return Posting{}, ErrInsufficientStock
		}
		cost := before.issueCost(q)
		p.QuantityDeltaMilli, p.ValueDeltaCentavos = -q, -cost
		if c.Kind == Sale {
			p.RevenueCentavos, p.CostCentavos = amount, cost
		} else {
			p.ExpenseCentavos = cost
		}
	case Count:
		delta := q - before.QuantityMilli
		if (delta > 0) != (amount > 0) {
			return Posting{}, ErrInvalid
		}
		if delta < 0 {
			amount = -before.issueCost(-delta)
		}
		p.QuantityDeltaMilli, p.ValueDeltaCentavos = delta, amount
		p.AdjustmentCentavos = amount
	case Expense, Service, OpeningReceivable, OpeningPayable, OpeningCash:
		if q != 0 || amount == 0 {
			return Posting{}, ErrInvalid
		}
		switch c.Kind {
		case Service:
			p.RevenueCentavos = amount
		case Expense:
			p.ExpenseCentavos = amount
		default:
			p.OpeningCentavos = amount
		}
	case Return, Reversal:
		if q != 0 || amount != 0 {
			return Posting{}, ErrInvalid
		}
		original := *c.Original
		if (c.Kind == Return && original.Kind != Sale && original.Kind != Service) || !original.consistentOriginal() {
			return Posting{}, ErrInvalid
		}
		if c.Kind == Reversal && !original.Kind.Direct() && before != original.After {
			return Posting{}, ErrStale
		}
		// Undo the latest state of a purchase first. The purchase itself
		// becomes reversible once none of its corrections remains.
		if (original.Kind == Correction) != (c.Acquired != nil) || c.Acquired != nil && *c.Acquired != original.AcquiredAfter {
			return Posting{}, ErrStale
		}
		p.AcquiredBefore, p.AcquiredAfter = original.AcquiredAfter, original.AcquiredBefore
		p.QuantityDeltaMilli = -original.QuantityDeltaMilli
		p.ValueDeltaCentavos = -original.ValueDeltaCentavos
		p.RevenueCentavos = -original.RevenueCentavos
		p.CostCentavos = -original.CostCentavos
		p.ExpenseCentavos = -original.ExpenseCentavos
		p.AdjustmentCentavos = -original.AdjustmentCentavos
		p.OpeningCentavos = -original.OpeningCentavos
	default:
		return Posting{}, ErrInvalid
	}
	p.After = Balance{
		QuantityMilli: before.QuantityMilli + p.QuantityDeltaMilli,
		ValueCentavos: before.ValueCentavos + p.ValueDeltaCentavos,
	}
	if !p.After.valid() {
		return Posting{}, ErrInvalid
	}
	return p, nil
}

// correct moves the difference of one purchase into the units assumed to
// remain from it, at most the whole pool. Whatever belongs to units that
// already left becomes a separate variance and never rewrites their cost
// (B-BR-FIS-130).
func (p *Posting) correct(acquired *Balance, quantity, value int64) error {
	if acquired == nil || !acquired.valid() || quantity == 0 && value == 0 {
		return ErrInvalid
	}
	if *acquired == (Balance{}) {
		return ErrStale
	}
	next := Balance{QuantityMilli: acquired.QuantityMilli + quantity, ValueCentavos: acquired.ValueCentavos + value}
	left := p.Before.QuantityMilli + quantity
	if !next.valid() || (next.QuantityMilli == 0) != (next.ValueCentavos == 0) || left > MaxQuantityMilli {
		return ErrInvalid
	}
	if left < 0 {
		return ErrInsufficientStock
	}
	stock := max(-p.Before.ValueCentavos, next.share(left)-acquired.share(p.Before.QuantityMilli))
	if left == 0 {
		stock = -p.Before.ValueCentavos
	}
	if variance := stock - value; variance > MaxValueCentavos || variance < -MaxValueCentavos {
		return ErrInvalid
	}
	p.AcquiredBefore, p.AcquiredAfter = *acquired, next
	p.QuantityDeltaMilli, p.ValueDeltaCentavos, p.AdjustmentCentavos = quantity, stock, stock-value
	return nil
}

// share values the units of a purchase that can still be in a pool.
func (b Balance) share(pool int64) int64 {
	if pool == 0 || b.QuantityMilli == 0 {
		return 0
	}
	return b.issueCost(min(pool, b.QuantityMilli))
}

// issueCost computes round_half_up(value * out / quantity) for 0 < out <=
// quantity. Dividing first bounds the remainder product by 10^18 and the
// whole part by 10^12 without losing a fraction or allocating big integers.
func (b Balance) issueCost(out int64) int64 {
	q, v := b.QuantityMilli, b.ValueCentavos
	return (v/q)*out + ((v%q)*out+q/2)/q
}

// Rebuild from the stored balances and source totals before trusting signed
// deltas. Only original commands can reach Apply from here.
func (p Posting) consistentOriginal() bool {
	if !p.Before.valid() || !p.After.valid() {
		return false
	}
	cmd := Command{Kind: p.Kind}
	switch p.Kind {
	case Purchase, Opening:
		cmd.QuantityMilli = p.After.QuantityMilli - p.Before.QuantityMilli
		cmd.AmountCentavos = p.After.ValueCentavos - p.Before.ValueCentavos
	case Sale, Withdrawal:
		cmd.QuantityMilli = p.Before.QuantityMilli - p.After.QuantityMilli
		cmd.AmountCentavos = p.RevenueCentavos
	case Correction:
		cmd.QuantityMilli, cmd.Acquired = p.QuantityDeltaMilli, &p.AcquiredBefore
		cmd.AmountCentavos = p.ValueDeltaCentavos - p.AdjustmentCentavos
	case Count:
		cmd.QuantityMilli = p.After.QuantityMilli
		cmd.AmountCentavos = max(0, p.After.ValueCentavos-p.Before.ValueCentavos)
	case Transfer:
		return p.consistentMove()
	case Expense:
		cmd.AmountCentavos = p.ExpenseCentavos
	case Service:
		cmd.AmountCentavos = p.RevenueCentavos
	case OpeningReceivable, OpeningPayable, OpeningCash:
		cmd.AmountCentavos = p.OpeningCentavos
	default:
		return false
	}
	original, err := Apply(p.Before, cmd)
	return err == nil && original == p
}
