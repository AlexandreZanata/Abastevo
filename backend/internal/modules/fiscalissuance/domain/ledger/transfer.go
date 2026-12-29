package ledger

// Move takes a quantity out of one pool and puts it into another at the cost
// it had (B-BR-FIS-205). No part of the posting is revenue, cost, expense or
// adjustment, and both value deltas always add up to zero.
func Move(from, to Balance, quantity int64) (out, in Posting, err error) {
	if !from.valid() || !to.valid() || quantity < 1 || quantity > MaxQuantityMilli {
		return Posting{}, Posting{}, ErrInvalid
	}
	if quantity > from.QuantityMilli {
		return Posting{}, Posting{}, ErrInsufficientStock
	}
	cost := from.issueCost(quantity)
	out, in = moved(from, -quantity, -cost), moved(to, quantity, cost)
	if !out.After.valid() || !in.After.valid() {
		return Posting{}, Posting{}, ErrInvalid
	}
	return out, in, nil
}

func moved(before Balance, quantity, value int64) Posting {
	return Posting{Kind: Transfer, Before: before, QuantityDeltaMilli: quantity, ValueDeltaCentavos: value,
		After: Balance{QuantityMilli: before.QuantityMilli + quantity, ValueCentavos: before.ValueCentavos + value}}
}

// consistentMove rebuilds one side. The value that arrives is only known from
// the other pool, so the store and the database compare the two sides.
func (p Posting) consistentMove() bool {
	quantity := p.After.QuantityMilli - p.Before.QuantityMilli
	if quantity < 0 {
		out, _, err := Move(p.Before, Balance{}, -quantity)
		return err == nil && out == p
	}
	value := p.After.ValueCentavos - p.Before.ValueCentavos
	return quantity > 0 && value >= 0 && moved(p.Before, quantity, value) == p
}
