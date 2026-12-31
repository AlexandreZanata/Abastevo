package accountant

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-FIS-257. The months of a period, zero for a refused one.
func TestLeanContractPeriod(t *testing.T) {
	leancontract.Replay(t, "fis3/period", func(c struct{ From, To string }) int {
		p, err := ParsePeriod(c.From, c.To)
		if err != nil {
			if !errors.Is(err, ErrInvalid) || p != (Period{}) {
				t.Errorf("%s to %s: %+v, %v", c.From, c.To, p, err)
			}
			return 0
		}
		if p.Since.Format(month) != c.From || p.Until.AddDate(0, -1, 0).Format(month) != c.To || p.Since.Day() != 1 || p.Until.Day() != 1 {
			t.Errorf("%s to %s became %v to %v", c.From, c.To, p.Since, p.Until)
		}
		return p.Months()
	})
}

func TestLeanContractStatement(t *testing.T) {
	type out struct {
		Shown   bool
		Lines   [9]string
		Entries int64
	}
	view := func(r Result, err error) out {
		if err != nil {
			if !errors.Is(err, ErrInconsistent) || r != (Result{}) {
				t.Errorf("a refused statement has figures: %+v, %v", r, err)
			}
			return out{}
		}
		return out{true, [9]string{r.Gross, r.Returned, r.Reversed, r.Revenue, r.Cost, r.GrossProfit, r.Expense, r.Adjustment, r.Result}, r.Entries}
	}
	leancontract.Replay(t, "fis3/statement", func(c []struct {
		Amounts [7]string
		Entries int64
	}) out {
		var months []Facts
		for _, m := range c {
			a := m.Amounts
			months = append(months, Facts{Gross: a[0], Returned: a[1], Reversed: a[2], Revenue: a[3], Cost: a[4], Expense: a[5], Adjustment: a[6], Entries: m.Entries})
		}
		got := view(Total(months))
		if len(months) == 1 {
			if alone := view(months[0].Resolve()); alone != got {
				t.Errorf("one month alone is %+v and its total %+v", alone, got)
			}
		}
		return got
	})
}

func TestLeanContractAge(t *testing.T) {
	type out struct {
		Bucket Bucket
		Days   int
	}
	leancontract.Replay(t, "fis3/age", func(c struct{ Due, Today string }) out {
		bucket, err := BucketOf(c.Due, c.Today)
		days, daysErr := DaysOverdue(c.Due, c.Today)
		if (err == nil) != (daysErr == nil) || err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v and %v", c, err, daysErr)
		}
		return out{bucket, days}
	})
}

func TestLeanContractOpenBalance(t *testing.T) {
	type out struct {
		Accepted []bool
		Shown    []Aged
	}
	leancontract.Replay(t, "fis3/open-balance", func(c struct {
		Balance string
		Open    []Aged
	}) out {
		parts, got := NewParts(), out{Accepted: []bool{}, Shown: []Aged{}}
		for _, p := range c.Open {
			err := parts.Add(p.Bucket, p.Amount, p.Parts)
			if err != nil && !errors.Is(err, ErrInconsistent) {
				t.Error(err)
			}
			got.Accepted = append(got.Accepted, err == nil)
		}
		side, err := parts.Side(c.Balance)
		if err != nil {
			if !errors.Is(err, ErrInconsistent) || side.Total != "" || side.Buckets != nil {
				t.Errorf("a refused balance has figures: %+v, %v", side, err)
			}
			return got
		}
		if side.Total != c.Balance {
			t.Errorf("the balance %s is shown as %s", c.Balance, side.Total)
		}
		got.Shown = side.Buckets
		return got
	})
}
