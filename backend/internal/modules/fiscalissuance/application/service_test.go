package application

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

func TestEntryShapes(t *testing.T) {
	n, z, negative, large := int64(10), int64(0), int64(-1), int64(1<<53)
	id := "78d6ec4f-de16-43fa-bc17-413cfe83976e"
	for _, tc := range []struct {
		e     Input
		valid bool
	}{
		{Input{Kind: ledger.Purchase, SKU: "ABC-1", Unit: "UN", Quantity: &n, Amount: &n}, true},
		{Input{Kind: ledger.Purchase, SKU: "ABC-1", Unit: "UN", Amount: &n}, false},
		{Input{Kind: ledger.Purchase, SKU: "a@", Unit: "UN", Quantity: &n, Amount: &n}, false},
		{Input{Kind: ledger.Sale, SKU: "ABC-1", Unit: "UNK", Quantity: &n, Amount: &n}, false},
		{Input{Kind: ledger.Count, SKU: "ABC-1", Unit: "L", Quantity: &z}, false},
		{Input{Kind: ledger.Count, SKU: "ABC-1", Unit: "L", Quantity: &z, ExpectedRevision: &z}, true},
		{Input{Kind: ledger.Count, SKU: "ABC-1", Unit: "L", Quantity: &z, ExpectedRevision: &negative}, false},
		{Input{Kind: ledger.Count, SKU: "ABC-1", Unit: "L", Quantity: &z, ExpectedRevision: &large}, false},
		{Input{Kind: ledger.Purchase, SKU: "ABC-1", Unit: "L", Quantity: &n, Amount: &n, ExpectedRevision: &n}, false},
		{Input{Kind: ledger.Count, SKU: "ABC-1", Unit: "L"}, false},
		{Input{Kind: ledger.Return, OriginalID: id}, true},
		{Input{Kind: ledger.Reversal, OriginalID: id, Amount: &z}, false},
		{Input{Kind: ledger.Expense, Amount: &n}, true},
		{Input{Kind: ledger.Expense, Amount: &n, SKU: "F"}, false},
		{Input{Kind: "ISSUE"}, false},
		{Input{Kind: ledger.Correction, CorrectsID: id, QuantityDelta: &z, ValueDelta: &negative, ExpectedRevision: &n}, true},
		{Input{Kind: ledger.Correction, CorrectsID: id, QuantityDelta: &z, ValueDelta: &negative}, false},
		{Input{Kind: ledger.Correction, CorrectsID: id, QuantityDelta: &z, ValueDelta: &negative, ExpectedRevision: &z}, false},
		{Input{Kind: ledger.Correction, CorrectsID: id, ValueDelta: &n, ExpectedRevision: &n}, false},
		{Input{Kind: ledger.Correction, CorrectsID: id, QuantityDelta: &n, ExpectedRevision: &n}, false},
		{Input{Kind: ledger.Correction, CorrectsID: "x", QuantityDelta: &n, ValueDelta: &n, ExpectedRevision: &n}, false},
		{Input{Kind: ledger.Correction, CorrectsID: id, QuantityDelta: &n, ValueDelta: &n, ExpectedRevision: &n, SKU: "A"}, false},
		{Input{Kind: ledger.Reversal, OriginalID: id, CorrectsID: id}, false},
		{Input{Kind: ledger.Purchase, SKU: "ABC-1", Unit: "UN", Quantity: &n, Amount: &n, ValueDelta: &z}, false},
	} {
		if tc.e.Valid() != tc.valid {
			t.Errorf("shape %+v", tc.e)
		}
	}
}
