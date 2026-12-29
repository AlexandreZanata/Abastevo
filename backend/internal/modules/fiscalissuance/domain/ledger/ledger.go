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
)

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
// resolved from the immutable journal by the caller.
type Command struct {
	Kind           Kind
	QuantityMilli  int64
	AmountCentavos int64
	Original       *Posting
}

// Posting records signed effects. Cost is COGS, Expense covers withdrawals
// and direct expenses, and Adjustment keeps count variances separate.
type Posting struct {
	Kind               Kind
	Before, After      Balance
	QuantityDeltaMilli int64
	ValueDeltaCentavos int64
	RevenueCentavos    int64
	CostCentavos       int64
	ExpenseCentavos    int64
	AdjustmentCentavos int64
}

// Apply returns no posting on failure. Its caller must serialize the pool,
// verify ownership and prevent duplicate operations and corrections.
func Apply(before Balance, c Command) (Posting, error) {
	q, amount := c.QuantityMilli, c.AmountCentavos
	if !before.valid() || q < 0 || q > MaxQuantityMilli || amount < 0 || amount > MaxValueCentavos ||
		(c.Original != nil) != (c.Kind == Return || c.Kind == Reversal) {
		return Posting{}, ErrInvalid
	}
	p := Posting{Kind: c.Kind, Before: before}
	switch c.Kind {
	case Purchase:
		if q == 0 || amount == 0 {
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
	case Expense, Service:
		if q != 0 || amount == 0 {
			return Posting{}, ErrInvalid
		}
		if c.Kind == Service {
			p.RevenueCentavos = amount
		} else {
			p.ExpenseCentavos = amount
		}
	case Return, Reversal:
		if q != 0 || amount != 0 {
			return Posting{}, ErrInvalid
		}
		original := *c.Original
		if (c.Kind == Return && original.Kind != Sale && original.Kind != Service) || !original.consistentOriginal() {
			return Posting{}, ErrInvalid
		}
		if c.Kind == Reversal && original.Kind != Expense && original.Kind != Service && before != original.After {
			return Posting{}, ErrStale
		}
		p.QuantityDeltaMilli = -original.QuantityDeltaMilli
		p.ValueDeltaCentavos = -original.ValueDeltaCentavos
		p.RevenueCentavos = -original.RevenueCentavos
		p.CostCentavos = -original.CostCentavos
		p.ExpenseCentavos = -original.ExpenseCentavos
		p.AdjustmentCentavos = -original.AdjustmentCentavos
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
	case Purchase:
		cmd.QuantityMilli = p.After.QuantityMilli - p.Before.QuantityMilli
		cmd.AmountCentavos = p.After.ValueCentavos - p.Before.ValueCentavos
	case Sale, Withdrawal:
		cmd.QuantityMilli = p.Before.QuantityMilli - p.After.QuantityMilli
		cmd.AmountCentavos = p.RevenueCentavos
	case Count:
		cmd.QuantityMilli = p.After.QuantityMilli
		cmd.AmountCentavos = max(0, p.After.ValueCentavos-p.Before.ValueCentavos)
	case Expense:
		cmd.AmountCentavos = p.ExpenseCentavos
	case Service:
		cmd.AmountCentavos = p.RevenueCentavos
	default:
		return false
	}
	original, err := Apply(p.Before, cmd)
	return err == nil && original == p
}
