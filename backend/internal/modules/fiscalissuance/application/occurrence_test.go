package application

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

// B-BR-FIS-145. The day of the fact is optional and strictly written.
func TestOccurrenceDay(t *testing.T) {
	amount := int64(100)
	const id = "7b0e2a54-0000-4000-8000-000000000145"
	for day, want := range map[string]bool{
		"": true, "2026-11-30": true, "2000-01-01": true, "2024-02-29": true,
		"1999-12-31": true, // The store names the day as too early.
		"2026-02-29": false, "2026-1-1": false, "30/11/2026": false, "2026-11-30T00:00:00Z": false, " ": false, "0000-00-00": false,
	} {
		entry := Input{Kind: ledger.Expense, Amount: &amount, OccurredOn: day}
		fix := Input{Kind: ledger.Correction, CorrectsID: id, QuantityDelta: new(int64), ValueDelta: &amount, ExpectedRevision: &amount, OccurredOn: day}
		pay := CashInput{EntryID: id, Kind: "SETTLE", Method: "PIX", Reference: "SYNTHETIC-1", Amount: &amount, OccurredOn: day}
		undo := CashInput{EntryID: id, Kind: "REVERSE", OriginalID: id, OccurredOn: day}
		match := CashInput{EntryID: id, Kind: "MATCH", OriginalID: id, Direction: "IN", Reference: "SYNTHETIC-1", Amount: &amount, OccurredOn: day}
		if entry.Valid() != want || fix.Valid() != want || pay.Valid() != want || undo.Valid() != want {
			t.Errorf("%q: %v %v %v %v", day, entry.Valid(), fix.Valid(), pay.Valid(), undo.Valid())
		}
		if match.Valid() != (day == "") {
			t.Error("a statement check moves no money and has no day of its own")
		}
	}
	for _, c := range []struct {
		occurred, floor, today string
		want                   error
	}{
		{"2026-11-30", "2026-11-30", "2026-12-29", nil}, {"2026-12-29", "", "2026-12-29", nil}, {"2000-01-01", "", "2026-12-29", nil},
		{"2026-12-30", "", "2026-12-29", ErrAfterToday}, {"2026-11-29", "2026-11-30", "2026-12-29", ErrTooEarly}, {"1999-12-31", "", "2026-12-29", ErrTooEarly},
	} {
		if err := CheckOccurrence(c.occurred, c.floor, c.today); err != c.want {
			t.Error(c, err)
		}
	}
}
