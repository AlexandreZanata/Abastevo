package ledger

// ValidStockMovement checks one immutable merchandise fact against the
// posting rules, including the exact cost on a corrected sale (B-BR-FIS-033).
// The store binds the original ID, SKU, unit, organization and chronology.
func (p Posting) ValidStockMovement(original *Posting) bool {
	switch p.Kind {
	case Purchase, Sale, Withdrawal, Count, Correction:
		return original == nil && p.consistentOriginal()
	case Reversal, Return:
		if original == nil || original.Kind == Service || original.Kind == Expense {
			return false
		}
		cmd := Command{Kind: p.Kind, Original: original}
		if original.Kind == Correction {
			cmd.Acquired = &original.AcquiredAfter
		}
		expected, err := Apply(p.Before, cmd)
		return err == nil && expected == p
	default:
		return false
	}
}
