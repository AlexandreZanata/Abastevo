package archive

import (
	"errors"
	"testing"
)

// B-BR-FIS-252. The term is a setting. Without one, or under a hold, every
// document stays.
func TestDecide(t *testing.T) {
	for _, c := range []struct {
		start, today string
		term         Term
		held         bool
		want         Retention
	}{
		{"2026-12-22", "2099-01-01", 0, false, Retention{State: NoTerm}},
		{"2026-12-22", "2099-01-01", 0, true, Retention{State: Held}},
		{"2026-12-22", "2027-01-22", 1, false, Retention{Kept, "2027-01-22"}},
		{"2026-12-22", "2027-01-23", 1, false, Retention{TermEnded, "2027-01-22"}},
		{"2026-12-22", "2027-01-23", 1, true, Retention{Held, "2027-01-22"}},
		// 31 January plus one month has no such day. The term gets longer.
		{"2026-01-31", "2026-03-03", 1, false, Retention{Kept, "2026-03-03"}},
		{"2024-02-29", "2025-03-01", 12, false, Retention{Kept, "2025-03-01"}},
	} {
		got, err := Decide(c.start, c.today, c.term, c.held)
		if err != nil || got != c.want {
			t.Errorf("%s %d held=%v on %s: %v %v", c.start, c.term, c.held, c.today, got, err)
		}
	}
	for _, c := range []struct {
		start, today string
		term         Term
	}{{"", "2026-01-01", 1}, {"2026-02-30", "2026-03-01", 1}, {"2026-01-01", "", 1}, {"2026-01-01", "2026-01-01", -1}, {"2026-01-01", "2026-01-01", MaxTerm + 1}} {
		if got, err := Decide(c.start, c.today, c.term, false); !errors.Is(err, ErrInvalid) || got != (Retention{}) {
			t.Error("an unknown date or term produced a decision", c, got, err)
		}
	}
}

// B-BR-FIS-253. A hold and its release alternate on the revision that the
// person saw.
func TestNext(t *testing.T) {
	const reason = Reason("TAX_AUDIT")
	for _, c := range []struct {
		current, expected int
		action            Action
		reason            Reason
		next              int
		err               error
	}{
		{0, 0, Place, reason, 1, nil},
		{1, 1, Release, reason, 2, nil},
		{2, 2, Place, "LITIGATION", 3, nil},
		{0, 0, Release, reason, 0, ErrStale},
		{1, 1, Place, reason, 0, ErrStale},
		{2, 1, Release, reason, 0, ErrStale},
		{0, 0, "REMOVE", reason, 0, ErrInvalid},
		{0, 0, Place, "", 0, ErrInvalid},
		{0, 0, Place, "case 123", 0, ErrInvalid},
		{0, -1, Place, reason, 0, ErrInvalid},
	} {
		if next, err := Next(c.current, c.expected, c.action, c.reason); next != c.next || !errors.Is(err, c.err) {
			t.Error(c, next, err)
		}
	}
	if HeldAt(0) || !HeldAt(1) || HeldAt(2) {
		t.Fatal("hold state")
	}
}
