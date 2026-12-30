package ledger

const (
	CustomerReturn Kind = "CUSTOMER_RETURN"
	SupplierReturn Kind = "SUPPLIER_RETURN"
)

// QuantityReturn identifies a return against an original sale or purchase
// with its own remaining quantity and face (B-BR-FIS-275 through 277).
func (k Kind) QuantityReturn() bool { return k == CustomerReturn || k == SupplierReturn }

// ReturnByQuantity prices one part of a merchandise return. The store binds
// source to the original and freezes the last corrected purchase as base.
// Remaining holds the quantity and face just before this return.
func ReturnByQuantity(before Balance, source Posting, base, remaining Balance, quantity int64) (Posting, error) {
	if !before.valid() || !base.valid() || !remaining.valid() || base.QuantityMilli == 0 || base.ValueCentavos == 0 ||
		quantity < 1 || quantity > MaxQuantityMilli || remaining.QuantityMilli > base.QuantityMilli ||
		(source.Kind != Sale && source.Kind != Purchase) || !source.consistentOriginal() {
		return Posting{}, ErrInvalid
	}
	if source.Kind == Sale && (base.QuantityMilli != -source.QuantityDeltaMilli || base.ValueCentavos != source.RevenueCentavos) {
		return Posting{}, ErrInvalid
	}
	returned := base.QuantityMilli - remaining.QuantityMilli
	if remaining.ValueCentavos != base.ValueCentavos-base.share(returned) {
		return Posting{}, ErrInvalid
	}
	if quantity > remaining.QuantityMilli {
		return Posting{}, ErrStale
	}

	// Subtract cumulative shares. Rounding each part on its own could
	// issue more than the original credit or leave a balance at the end.
	end := returned + quantity
	after := Balance{remaining.QuantityMilli - quantity, base.ValueCentavos - base.share(end)}
	credit := remaining.ValueCentavos - after.ValueCentavos
	p := Posting{Before: before, AcquiredBefore: remaining, AcquiredAfter: after}
	if source.Kind == Sale {
		cost := Balance{base.QuantityMilli, source.CostCentavos}
		restore := cost.share(end) - cost.share(returned)
		p.Kind = CustomerReturn
		p.QuantityDeltaMilli, p.ValueDeltaCentavos = quantity, restore
		p.RevenueCentavos, p.CostCentavos = -credit, -restore
	} else {
		if quantity > before.QuantityMilli {
			return Posting{}, ErrInsufficientStock
		}
		removed := before.issueCost(quantity)
		p.Kind = SupplierReturn
		p.QuantityDeltaMilli, p.ValueDeltaCentavos = -quantity, -removed
		p.AdjustmentCentavos = credit - removed
	}
	p.After = Balance{before.QuantityMilli + p.QuantityDeltaMilli, before.ValueCentavos + p.ValueDeltaCentavos}
	if !p.After.valid() {
		return Posting{}, ErrInvalid
	}
	return p, nil
}
