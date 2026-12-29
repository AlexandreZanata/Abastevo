package ledger

import (
	"errors"
	"testing"
)

// B-BR-FIS-141 to 143. What the company already had is not a result.
func TestOpeningsHaveNoResult(t *testing.T) {
	stock, err := Apply(Balance{}, Command{Kind: Opening, QuantityMilli: 5_000, AmountCentavos: 700})
	if err != nil || stock != (Posting{Kind: Opening, After: Balance{5_000, 700}, QuantityDeltaMilli: 5_000, ValueDeltaCentavos: 700}) || !stock.ValidStockMovement(nil) {
		t.Fatal(stock, err)
	}
	undo, err := Apply(stock.After, Command{Kind: Reversal, Original: &stock})
	if err != nil || undo.After != (Balance{}) || !undo.ValidStockMovement(&stock) {
		t.Fatal(undo, err)
	}
	if _, err := Apply(Balance{4_000, 560}, Command{Kind: Reversal, Original: &stock}); !errors.Is(err, ErrStale) {
		t.Fatal("reversed an opening with later movements", err)
	}
	for _, kind := range []Kind{OpeningReceivable, OpeningPayable, OpeningCash} {
		p, err := Apply(Balance{}, Command{Kind: kind, AmountCentavos: 900})
		if err != nil || p != (Posting{Kind: kind, OpeningCentavos: 900}) || p.ValidStockMovement(nil) {
			t.Fatal(kind, p, err)
		}
		undo, err := Apply(Balance{}, Command{Kind: Reversal, Original: &p})
		if err != nil || undo != (Posting{Kind: Reversal, OpeningCentavos: -900}) || undo.ValidStockMovement(&p) {
			t.Fatal(kind, undo, err)
		}
		if _, err := Apply(Balance{}, Command{Kind: Return, Original: &p}); !errors.Is(err, ErrInvalid) {
			t.Fatal("returned an opening", kind, err)
		}
		p.RevenueCentavos = 1
		if _, err := Apply(Balance{}, Command{Kind: Reversal, Original: &p}); !errors.Is(err, ErrInvalid) {
			t.Fatal("reversed a corrupt opening", kind, err)
		}
	}
	for _, c := range []struct {
		before Balance
		cmd    Command
	}{
		{Balance{1, 1}, Command{Kind: Opening, QuantityMilli: 1, AmountCentavos: 1}},
		{Balance{1, 0}, Command{Kind: Opening, QuantityMilli: 1, AmountCentavos: 1}},
		{Balance{}, Command{Kind: Opening, QuantityMilli: 1}},
		{Balance{}, Command{Kind: Opening, AmountCentavos: 1}},
		{Balance{}, Command{Kind: Opening, QuantityMilli: 1, AmountCentavos: MaxValueCentavos + 1}},
		{Balance{}, Command{Kind: OpeningCash}},
		{Balance{}, Command{Kind: OpeningPayable, QuantityMilli: 1, AmountCentavos: 1}},
		{Balance{}, Command{Kind: OpeningReceivable, AmountCentavos: -1}},
	} {
		if p, err := Apply(c.before, c.cmd); !errors.Is(err, ErrInvalid) || p != (Posting{}) {
			t.Fatal(c, p, err)
		}
	}
}
