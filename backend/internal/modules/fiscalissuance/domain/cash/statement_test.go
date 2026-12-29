package cash

import (
	"fmt"
	"slices"
	"testing"
)

func observations(n int) []Observation {
	rows := make([]Observation, n)
	for i := range rows {
		d := fmt.Sprintf("%064x", i+7)
		rows[i] = Observation{EntryID: "expense", OriginalID: fmt.Sprint(i), Account: Account{Kind: "EXPENSE", Face: 1000, Paid: int64(n), Revision: int64(n + 1), Unmatched: int64(n)}, Command: Command{
			Kind: "MATCH", Revision: int64(n + 1), Amount: 1, Direction: "OUT", Digest: d,
			Original: &Event{Kind: "SETTLE", Amount: 1, Direction: "OUT", Method: "PIX", Digest: d},
		}}
	}
	return rows
}
func TestStatementOrderedPlan(t *testing.T) {
	for n := 1; n <= 20; n++ {
		rows := observations(n)
		before := slices.Clone(rows)
		got, err := PlanMatches(rows)
		if err != nil || len(got) != n || !slices.Equal(before, rows) {
			t.Fatalf("plan size %d: %v", n, err)
		}
		for i, post := range got {
			if post.Revision != int64(n+i+1) || post.Event != (Event{Kind: "MATCH", Amount: 1, Direction: "OUT", Method: "PIX"}) || rows[i].Command.Original.Matched {
				t.Fatalf("unexpected event at %d of %d", i, n)
			}
		}
	}
	rows := observations(3)
	rows[1].EntryID = "returned"
	rows[1].Account = Account{Kind: "SALE", Corrected: true, Face: 400, Paid: 0, Revision: 4, Unmatched: 2}
	rows[1].Command.Original.Kind = "REFUND"
	got, err := PlanMatches(rows)
	if err != nil || len(got) != 3 || got[0].Revision != 4 || got[1].Revision != 4 || got[2].Revision != 5 {
		t.Fatal("interleaved refund")
	}
}
func TestStatementRejectsEntirePlan(t *testing.T) {
	for _, n := range []int{0, 21} {
		if got, err := PlanMatches(observations(n)); err != ErrInvalid || got != nil {
			t.Fatal("batch size")
		}
	}
	for _, tc := range []struct {
		mutate func(*Observation)
		want   error
	}{
		{func(r *Observation) { r.Command.Original.Reversed = true }, ErrConflict},
		{func(r *Observation) { r.Command.Original.Matched = true }, ErrConflict},
		{func(r *Observation) { r.Command.Original.Digest = reference }, ErrConflict},
		{func(r *Observation) { r.Command.Amount = 2 }, ErrConflict},
		{func(r *Observation) { r.Command.Direction = "IN" }, ErrConflict},
		{func(r *Observation) { r.Command.Revision++ }, ErrConflict},
		{func(r *Observation) { r.OriginalID = "0" }, ErrInvalid},
		{func(r *Observation) { r.Command.Digest = fmt.Sprintf("%064x", 7) }, ErrInvalid},
		{func(r *Observation) { r.Command.Kind = "REVERSE" }, ErrInvalid},
		{func(r *Observation) { r.EntryID = "" }, ErrInvalid},
		{func(r *Observation) { r.Account.Face++ }, ErrUnavailable},
		{func(r *Observation) { r.Command.Original = nil }, ErrConflict},
	} {
		rows := observations(20)
		tc.mutate(&rows[19])
		if got, err := PlanMatches(rows); err != tc.want || got != nil {
			t.Errorf("last invalid observation: %v, want %v", err, tc.want)
		}
	}
	rows := observations(2)
	for i := range rows {
		rows[i].Command.Revision = safe - 2
		rows[i].Account.Revision = safe - 2
	}
	if got, err := PlanMatches(rows); err != ErrConflict || got != nil {
		t.Error("reserved revision capacity")
	}
}
