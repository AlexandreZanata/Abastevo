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
		{Input{ledger.Purchase, "ABC-1", "UN", &n, &n, "", nil, ""}, true},
		{Input{ledger.Purchase, "ABC-1", "UN", nil, &n, "", nil, ""}, false},
		{Input{ledger.Purchase, "a@", "UN", &n, &n, "", nil, ""}, false},
		{Input{ledger.Sale, "ABC-1", "UNK", &n, &n, "", nil, ""}, false},
		{Input{ledger.Count, "ABC-1", "L", &z, nil, "", nil, ""}, false},
		{Input{ledger.Count, "ABC-1", "L", &z, nil, "", &z, ""}, true},
		{Input{ledger.Count, "ABC-1", "L", &z, nil, "", &negative, ""}, false},
		{Input{ledger.Count, "ABC-1", "L", &z, nil, "", &large, ""}, false},
		{Input{ledger.Purchase, "ABC-1", "L", &n, &n, "", &n, ""}, false},
		{Input{ledger.Count, "ABC-1", "L", nil, nil, "", nil, ""}, false},
		{Input{Kind: ledger.Return, OriginalID: id}, true},
		{Input{Kind: ledger.Reversal, OriginalID: id, Amount: &z}, false},
		{Input{Kind: ledger.Expense, Amount: &n}, true},
		{Input{Kind: ledger.Expense, Amount: &n, SKU: "F"}, false},
		{Input{Kind: "ISSUE"}, false},
	} {
		if tc.e.Valid() != tc.valid {
			t.Errorf("shape %+v", tc.e)
		}
	}
}
