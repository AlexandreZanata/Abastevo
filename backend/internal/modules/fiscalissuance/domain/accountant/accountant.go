// Package accountant proves the arithmetic of what leaves the ledger for the
// accountant: a management income statement and the age of open balances. All
// amounts are exact integer centavos in decimal text, because a sum of a year
// has no bound that an int64 or a browser number can promise.
package accountant

import (
	"errors"
	"math/big"
	"slices"
	"time"
)

var (
	ErrInvalid = errors.New("fiscal accountant: invalid period")
	// ErrInconsistent refuses figures that do not add up. They are never shown.
	ErrInconsistent = errors.New("fiscal accountant: figures do not add up")
)

// MaxMonths bounds one statement and one list.
const MaxMonths = 12

const month = "2006-01"

// Period is a run of whole calendar months. Until is not part of it.
type Period struct{ Since, Until time.Time }

// ParsePeriod accepts the first and the last month, both included.
func ParsePeriod(from, to string) (Period, error) {
	since, err := parseMonth(from)
	if err != nil {
		return Period{}, err
	}
	last, err := parseMonth(to)
	if err != nil {
		return Period{}, err
	}
	p := Period{Since: since, Until: last.AddDate(0, 1, 0)}
	if n := p.Months(); n < 1 || n > MaxMonths {
		return Period{}, ErrInvalid
	}
	return p, nil
}

func parseMonth(raw string) (time.Time, error) {
	t, err := time.Parse(month, raw)
	if err != nil || t.Format(month) != raw || t.Year() < 2000 || t.Year() > 2099 {
		return time.Time{}, ErrInvalid
	}
	return t, nil
}

func (p Period) Months() int {
	return (p.Until.Year()-p.Since.Year())*12 + int(p.Until.Month()) - int(p.Since.Month())
}

// Result is one month of the income statement, or the total of all of them.
// It is a management figure before any tax (B-BR-FIS-257).
type Result struct {
	Gross       string `json:"gross_revenue_centavos"`
	Returned    string `json:"returned_centavos"`
	Reversed    string `json:"reversed_centavos"`
	Revenue     string `json:"revenue_centavos"`
	Cost        string `json:"cost_centavos"`
	GrossProfit string `json:"gross_profit_centavos"`
	Expense     string `json:"expense_centavos"`
	Adjustment  string `json:"adjustment_centavos"`
	Result      string `json:"result_centavos"`
	Entries     int64  `json:"entries"`
}

// Facts are the sums that the ledger gives for one month.
type Facts struct {
	Gross, Returned, Reversed, Revenue, Cost, Expense, Adjustment string
	Entries                                                       int64
}

// Resolve derives the subtotals and refuses a month whose gross revenue less
// returns and reversals is not its net revenue.
func (f Facts) Resolve() (Result, error) {
	var gross, returned, reversed, revenue, cost, expense, adjustment big.Int
	for raw, into := range map[*string]*big.Int{&f.Gross: &gross, &f.Returned: &returned, &f.Reversed: &reversed, &f.Revenue: &revenue,
		&f.Cost: &cost, &f.Expense: &expense, &f.Adjustment: &adjustment} {
		if err := amount(into, *raw); err != nil {
			return Result{}, err
		}
	}
	net := new(big.Int).Sub(new(big.Int).Sub(&gross, &returned), &reversed)
	if gross.Sign() < 0 || returned.Sign() < 0 || reversed.Sign() < 0 || f.Entries < 0 || net.Cmp(&revenue) != 0 {
		return Result{}, ErrInconsistent
	}
	profit := new(big.Int).Sub(&revenue, &cost)
	result := new(big.Int).Add(new(big.Int).Sub(profit, &expense), &adjustment)
	return Result{Gross: f.Gross, Returned: f.Returned, Reversed: f.Reversed, Revenue: f.Revenue, Cost: f.Cost, GrossProfit: profit.String(),
		Expense: f.Expense, Adjustment: f.Adjustment, Result: result.String(), Entries: f.Entries}, nil
}

// Total adds whole months. It proves each month too: two wrong months could
// add up to a right total.
func Total(months []Facts) (Result, error) {
	var sums [7]big.Int
	var entries int64
	for _, m := range months {
		if _, err := m.Resolve(); err != nil {
			return Result{}, err
		}
		for i, raw := range []string{m.Gross, m.Returned, m.Reversed, m.Revenue, m.Cost, m.Expense, m.Adjustment} {
			var v big.Int
			if err := amount(&v, raw); err != nil {
				return Result{}, err
			}
			sums[i].Add(&sums[i], &v)
		}
		entries += m.Entries
	}
	return Facts{Gross: sums[0].String(), Returned: sums[1].String(), Reversed: sums[2].String(), Revenue: sums[3].String(),
		Cost: sums[4].String(), Expense: sums[5].String(), Adjustment: sums[6].String(), Entries: entries}.Resolve()
}

func amount(into *big.Int, raw string) error {
	if _, ok := into.SetString(raw, 10); !ok || into.String() != raw {
		return ErrInconsistent
	}
	return nil
}

// Bucket is the age of an open part at the cutoff.
type Bucket string

const (
	NotDue  Bucket = "NOT_DUE" // due today or later
	Month   Bucket = "DAYS_1_30"
	Second  Bucket = "DAYS_31_60"
	Third   Bucket = "DAYS_61_90"
	Older   Bucket = "OVER_90"
	Undated Bucket = "UNDATED" // no due date was recorded, so no age is claimed
)

// Buckets is the fixed order of every answer.
var Buckets = [...]Bucket{NotDue, Month, Second, Third, Older, Undated}

// DaysOverdue counts whole calendar days. A part without a due date, or due
// today or later, has none.
func DaysOverdue(due, today string) (int, error) {
	now, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return 0, ErrInvalid
	}
	if due == "" {
		return 0, nil
	}
	day, err := time.Parse(time.DateOnly, due)
	if err != nil {
		return 0, ErrInvalid
	}
	return max(0, int(now.Sub(day)/(24*time.Hour))), nil
}

// BucketOf ages one due date.
func BucketOf(due, today string) (Bucket, error) {
	days, err := DaysOverdue(due, today)
	switch {
	case err != nil:
		return "", err
	case due == "":
		return Undated, nil
	case days == 0:
		return NotDue, nil
	case days <= 30:
		return Month, nil
	case days <= 60:
		return Second, nil
	case days <= 90:
		return Third, nil
	}
	return Older, nil
}

// Aged is the open balance of one bucket and how many open parts it has.
type Aged struct {
	Bucket Bucket `json:"bucket"`
	Amount string `json:"amount_centavos"`
	Parts  int64  `json:"parts"`
}

// Side is what the company has to receive, or to pay.
type Side struct {
	Total   string `json:"total_centavos"`
	Buckets []Aged `json:"buckets"`
}

// Parts collects the open parts of one side.
type Parts struct {
	sums   [len(Buckets)]big.Int
	counts [len(Buckets)]int64
}

func NewParts() *Parts { return &Parts{} }

// Add accepts the sum of n parts of one bucket. Nothing open is no part.
func (p *Parts) Add(bucket Bucket, sum string, n int64) error {
	at := slices.Index(Buckets[:], bucket)
	var v big.Int
	if at < 0 || n < 1 || amount(&v, sum) != nil || v.Sign() <= 0 {
		return ErrInconsistent
	}
	p.sums[at].Add(&p.sums[at], &v)
	p.counts[at] += n
	return nil
}

// Side puts the buckets in the fixed order and refuses them unless they add up
// to the balance of the accounts, which was computed without any due date.
func (p *Parts) Side(balance string) (Side, error) {
	var total, sum big.Int
	if err := amount(&total, balance); err != nil {
		return Side{}, err
	}
	out := Side{Total: balance, Buckets: make([]Aged, len(Buckets))}
	for i, bucket := range Buckets {
		out.Buckets[i] = Aged{Bucket: bucket, Amount: p.sums[i].String(), Parts: p.counts[i]}
		sum.Add(&sum, &p.sums[i])
	}
	if sum.Cmp(&total) != 0 {
		return Side{}, ErrInconsistent
	}
	return out, nil
}
