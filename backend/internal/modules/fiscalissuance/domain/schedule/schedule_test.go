package schedule

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

const today = "2027-01-01"

func terms() []Line {
	return []Line{{"2026-12-31", 200}, {today, 300}, {"2027-01-02", 500}}
}

// B-BR-FIS-020. A clear is explicit. Partial payment never reduces the
// original face that new terms must cover.
func TestValidateRequiresExactFaceAndOrderedCalendarDates(t *testing.T) {
	const maxAmount = ledger.MaxValueCentavos
	for _, tc := range []struct {
		name  string
		face  int64
		lines []Line
		want  error
	}{
		{"clear", 1000, []Line{}, nil},
		{"missing", 1000, nil, ErrInvalid},
		{"past and future", 1000, terms(), nil},
		{"too little", 1001, terms(), ErrInvalid},
		{"too much", 999, terms(), ErrInvalid},
		{"zero face", 0, []Line{}, ErrInvalid},
		{"negative face", -1, []Line{}, ErrInvalid},
		{"excess face", maxAmount + 1, []Line{{today, maxAmount + 1}}, ErrInvalid},
		{"one cent", 1, []Line{{today, 1}}, nil},
		{"full range", maxAmount, []Line{{"2000-01-01", 1}, {"2000-02-29", 1}, {"2099-12-31", maxAmount - 2}}, nil},
		{"zero line", 1000, []Line{{today, 0}, {"2027-01-02", 1000}}, ErrInvalid},
		{"negative line", 1000, []Line{{today, -1}, {"2027-01-02", 1001}}, ErrInvalid},
		{"out of range", maxAmount, []Line{{today, math.MaxInt64}}, ErrInvalid},
		{"overflow", 1, []Line{{"2026-12-31", math.MaxInt64}, {today, math.MaxInt64}, {"2027-01-02", 3}}, ErrInvalid},
		{"duplicate dates", 2, []Line{{today, 1}, {today, 1}}, ErrInvalid},
		{"backwards", 2, []Line{{today, 1}, {"2026-12-31", 1}}, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.lines)
			if err := Validate(tc.face, tc.lines); err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if !slices.Equal(before, tc.lines) {
				t.Fatal("validation mutated the plan")
			}
			if tc.want != nil && tc.lines != nil {
				got, err := Allocate(tc.face, 0, false, today, tc.lines)
				if err != ErrUnavailable || got != nil {
					t.Fatal("malformed stored plan produced a forecast")
				}
			}
		})
	}
}

func TestRejectInvalidCivilDaysInTermsAndLocalClock(t *testing.T) {
	for _, day := range []string{"", "1999-12-31", "2100-01-01", "2027-02-29", "2027-00-12", "2027-13-01", "2027-10-00", "2027-04-31", "2027-1-01", "2027-01-1", "2027/01/01", " 2027-01-01", "2027-01-01\n", "2027-01-01T00:00:00Z"} {
		if Validate(1, []Line{{day, 1}}) != ErrInvalid {
			t.Errorf("accepted due date %q", day)
		}
		if got, err := Allocate(1000, 0, false, day, terms()); err != ErrUnavailable || got != nil {
			t.Errorf("accepted local day %q", day)
		}
	}
}

func TestAllocationCalendarAndCompensation(t *testing.T) {
	lines := terms()
	for _, tc := range []struct {
		paid      int64
		corrected bool
		want      []Installment
	}{
		{0, false, []Installment{{1, "2026-12-31", 200, 0, 200, "OVERDUE"}, {2, today, 300, 0, 300, "TODAY"}, {3, "2027-01-02", 500, 0, 500, "UPCOMING"}}},
		{510, false, []Installment{{1, "2026-12-31", 200, 200, 0, "PAID"}, {2, today, 300, 300, 0, "PAID"}, {3, "2027-01-02", 500, 10, 490, "UPCOMING"}}},
		{270, false, []Installment{{1, "2026-12-31", 200, 200, 0, "PAID"}, {2, today, 300, 70, 230, "TODAY"}, {3, "2027-01-02", 500, 0, 500, "UPCOMING"}}},
		{100, false, []Installment{{1, "2026-12-31", 200, 100, 100, "OVERDUE"}, {2, today, 300, 0, 300, "TODAY"}, {3, "2027-01-02", 500, 0, 500, "UPCOMING"}}},
		{1000, true, []Installment{{1, "2026-12-31", 200, 0, 0, "CANCELLED"}, {2, today, 300, 0, 0, "CANCELLED"}, {3, "2027-01-02", 500, 0, 0, "CANCELLED"}}},
	} {
		got, err := Allocate(1000, tc.paid, tc.corrected, today, lines)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Fatalf("paid=%d corrected=%v got %+v (%v)", tc.paid, tc.corrected, got, err)
		}
	}
	if !slices.Equal(lines, terms()) {
		t.Fatal("allocation mutated terms")
	}
	// Rescheduling redistributes the same net paid amount.
	got, err := Allocate(1000, 270, false, "2027-02-28", []Line{{"2027-02-28", 400}, {"2027-03-31", 600}})
	if err != nil || !slices.Equal(got, []Installment{{1, "2027-02-28", 400, 270, 130, "TODAY"}, {2, "2027-03-31", 600, 0, 600, "UPCOMING"}}) {
		t.Fatal("reschedule lost previous payment")
	}
}

func TestAbsentOrClearedPlanIsAnEmptyArray(t *testing.T) {
	for _, lines := range [][]Line{nil, {}} {
		for _, corrected := range []bool{false, true} {
			got, err := Allocate(1000, 250, corrected, today, lines)
			if err != nil || got == nil || len(got) != 0 {
				t.Fatal("unscheduled account returned a synthetic installment or null")
			}
		}
	}
	for _, paid := range []int64{-1, 1001, math.MaxInt64} {
		if got, err := Allocate(1000, paid, true, today, terms()); err != ErrUnavailable || got != nil {
			t.Fatal("invalid corrected position")
		}
	}
}

func TestInstallmentWireShape(t *testing.T) {
	in, err := json.Marshal(Line{today, 42})
	if err != nil || string(in) != `{"due_date":"2027-01-01","amount_centavos":42}` {
		t.Fatal("unexpected input shape")
	}
	lines, err := Allocate(42, 1, false, today, []Line{{today, 42}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(lines)
	if err != nil || string(out) != `[{"number":1,"due_date":"2027-01-01","amount_centavos":42,"paid_centavos":1,"balance_centavos":41,"state":"TODAY"}]` {
		t.Fatal("unexpected projection shape")
	}
}

// B-BR-FIS-021. At every possible payment boundary the first k lines
// absorb exactly the lesser of the net payment and their original face.
func TestFIFOConservesEveryCentAcrossAllSupportedPlanLengths(t *testing.T) {
	day := time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)
	var face int64
	var lines []Line
	for n := 1; n <= 61; n++ {
		amount := int64(n%5 + 1)
		lines = append(lines, Line{day.Format(time.DateOnly), amount})
		day = day.AddDate(0, 0, 1)
		face += amount
		if n > 60 {
			if Validate(face, lines) != ErrInvalid {
				t.Fatal("accepted more than 60 installments")
			}
			break
		}
		for paid := int64(0); paid <= face; paid++ {
			got, err := Allocate(face, paid, false, "2028-02-29", lines)
			if err != nil || len(got) != n {
				t.Fatalf("length %d: %v", n, err)
			}
			var allocated, total int64
			for i, line := range got {
				allocated += line.Paid
				total += line.Amount
				if line.Number != i+1 || line.DueDate != lines[i].DueDate || line.Amount != lines[i].Amount || line.Paid < 0 || line.Balance < 0 || line.Paid+line.Balance != line.Amount || allocated != min(paid, total) || (line.State == "PAID") != (line.Balance == 0) {
					t.Fatalf("FIFO violated for %d lines, paid %d at line %d", n, paid, i+1)
				}
			}
		}
	}
}
