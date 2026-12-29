package accountant

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestParsePeriodAcceptsOneToTwelveWholeMonths(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		months   int
	}{
		{"2026-12", "2026-12", 1}, {"2026-01", "2026-12", 12}, {"2026-03", "2027-02", 12}, {"2000-01", "2000-01", 1}, {"2099-12", "2099-12", 1},
		{"2026-01", "2027-01", 0}, {"2026-12", "2026-11", 0}, {"1999-12", "2000-01", 0}, {"2099-12", "2100-01", 0},
		{"2026-1", "2026-12", 0}, {"2026-13", "2026-13", 0}, {"", "", 0}, {"2026-12-01", "2026-12-01", 0},
	} {
		p, err := ParsePeriod(tc.from, tc.to)
		if tc.months == 0 {
			if !errors.Is(err, ErrInvalid) || p != (Period{}) {
				t.Errorf("%s to %s was accepted: %+v, %v", tc.from, tc.to, p, err)
			}
			continue
		}
		if err != nil || p.Months() != tc.months || p.Since.Format("2006-01-02") != tc.from+"-01" || p.Until.AddDate(0, -1, 0).Format("2006-01") != tc.to {
			t.Errorf("%s to %s: %+v, %v", tc.from, tc.to, p, err)
		}
	}
}

func facts() Facts {
	return Facts{Gross: "100000", Returned: "20000", Reversed: "5000", Revenue: "75000", Cost: "30000", Expense: "10000", Adjustment: "-1500", Entries: 7}
}

// B-BR-FIS-257. Every subtotal is derived here, never trusted.
func TestResultAddsUpToTheCentavo(t *testing.T) {
	got, err := facts().Resolve()
	want := Result{Gross: "100000", Returned: "20000", Reversed: "5000", Revenue: "75000", Cost: "30000", GrossProfit: "45000", Expense: "10000", Adjustment: "-1500", Result: "33500", Entries: 7}
	if err != nil || got != want {
		t.Fatalf("%+v, %v", got, err)
	}
	// A month of returns only: negative net revenue and negative cost.
	back := Facts{Gross: "0", Returned: "700", Reversed: "0", Revenue: "-700", Cost: "-300", Expense: "0", Adjustment: "0", Entries: 1}
	if got, err = back.Resolve(); err != nil || got.GrossProfit != "-400" || got.Result != "-400" {
		t.Fatalf("%+v, %v", got, err)
	}
	// Beyond an int64, exactly.
	huge := Facts{Gross: "92233720368547758079999", Returned: "0", Reversed: "0", Revenue: "92233720368547758079999", Cost: "1", Expense: "0", Adjustment: "0", Entries: 1}
	if got, err = Total([]Facts{huge, huge, back}); err != nil || got.Gross != "184467440737095516159998" || got.Result != "184467440737095516159596" || got.Entries != 3 {
		t.Fatalf("%+v, %v", got, err)
	}
	if got, err = Total(nil); err != nil || got.Result != "0" || got.Entries != 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	for name, change := range map[string]func(*Facts){
		"another net":       func(f *Facts) { f.Revenue = "75001" },
		"a missing return":  func(f *Facts) { f.Returned = "0" },
		"a negative return": func(f *Facts) { f.Returned, f.Reversed = "-5000", "30000" },
		"a negative gross":  func(f *Facts) { f.Gross, f.Returned, f.Reversed, f.Revenue = "-1", "0", "0", "-1" },
		"a decimal":         func(f *Facts) { f.Cost = "300.00" },
		"no amount":         func(f *Facts) { f.Expense = "" },
		"another spelling":  func(f *Facts) { f.Adjustment = "+1" },
		"negative count":    func(f *Facts) { f.Entries = -1 },
	} {
		f := facts()
		change(&f)
		if got, err := f.Resolve(); !errors.Is(err, ErrInconsistent) || got != (Result{}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		if _, err := Total([]Facts{facts(), f}); !errors.Is(err, ErrInconsistent) {
			t.Errorf("%s in a total: %v", name, err)
		}
	}
}

func TestBucketBoundaries(t *testing.T) {
	const today = "2027-03-01"
	now, _ := time.Parse(time.DateOnly, today)
	for days, want := range map[int]Bucket{-400: NotDue, -1: NotDue, 0: NotDue, 1: Month, 30: Month, 31: Second, 60: Second, 61: Third, 90: Third, 91: Older, 9000: Older} {
		due := now.AddDate(0, 0, -days).Format(time.DateOnly)
		if got, err := BucketOf(due, today); err != nil || got != want {
			t.Errorf("%d days: %s, %v", days, got, err)
		}
		if got, err := DaysOverdue(due, today); err != nil || got != max(0, days) {
			t.Errorf("%d days: %d, %v", days, got, err)
		}
	}
	if got, err := BucketOf("", today); err != nil || got != Undated {
		t.Errorf("no due date: %s, %v", got, err)
	}
	for _, tc := range [][2]string{{"2027-02-30", today}, {"2027-02-01", ""}, {"", "today"}} {
		if got, err := BucketOf(tc[0], tc[1]); err == nil || got != "" {
			t.Errorf("%v: %s", tc, got)
		}
	}
}

// B-BR-FIS-258. The buckets are shown only when they are the whole balance.
func TestPartsRefuseABalanceThatTheyAreNot(t *testing.T) {
	parts := NewParts()
	for _, part := range []Aged{{Older, "10", 1}, {Undated, "40", 1}, {NotDue, "1", 1}, {Undated, "50", 1}} {
		if err := parts.Add(part.Bucket, part.Amount, part.Parts); err != nil {
			t.Fatal(err)
		}
	}
	side, err := parts.Side("101")
	want := []Aged{{NotDue, "1", 1}, {Month, "0", 0}, {Second, "0", 0}, {Third, "0", 0}, {Older, "10", 1}, {Undated, "90", 2}}
	if err != nil || side.Total != "101" || !slices.Equal(side.Buckets, want) {
		t.Fatalf("%+v, %v", side, err)
	}
	for _, balance := range []string{"100", "102", "0", "-101", "", "101.0"} {
		if side, err := parts.Side(balance); !errors.Is(err, ErrInconsistent) || side.Buckets != nil {
			t.Errorf("balance %q: %+v, %v", balance, side, err)
		}
	}
	if side, err = NewParts().Side("0"); err != nil || side.Total != "0" || len(side.Buckets) != len(Buckets) {
		t.Fatalf("%+v, %v", side, err)
	}
	if _, err = NewParts().Side("1"); !errors.Is(err, ErrInconsistent) {
		t.Fatal("a balance without parts was accepted")
	}
	for name, part := range map[string]Aged{
		"negative": {NotDue, "-1", 1}, "nothing": {NotDue, "0", 1}, "unknown": {"LATER", "1", 1}, "no part": {NotDue, "1", 0}, "a decimal": {NotDue, "1.5", 1},
	} {
		fresh := NewParts()
		if err := fresh.Add(part.Bucket, part.Amount, part.Parts); !errors.Is(err, ErrInconsistent) {
			t.Errorf("%s was accepted", name)
		}
		if _, err := fresh.Side("0"); err != nil {
			t.Errorf("%s left something behind", name)
		}
	}
}
