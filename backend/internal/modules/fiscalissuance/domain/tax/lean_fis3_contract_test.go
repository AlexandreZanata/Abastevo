package tax

import (
	"errors"
	"fmt"
	"math/big"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanNumber struct {
	Value   int64
	Refusal string
}

// leanRefusal is the stable code and field, or empty without a refusal.
func leanRefusal(err error) string {
	if err == nil {
		return ""
	}
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		return err.Error()
	}
	return string(refusal.Code) + " " + refusal.Field
}

// leanDate writes the number yyyymmdd of the model as the date of the code.
func leanDate(n int) Date {
	if n == 0 {
		return ""
	}
	return Date(fmt.Sprintf("%04d-%02d-%02d", n/10000, n/100%100, n%100))
}

func TestLeanContractDivide(t *testing.T) {
	leancontract.Replay(t, "fis3/divide", func(c struct {
		N, D *big.Int
		Mode Rounding
	}) leanNumber {
		v, err := divide(c.N, c.D, c.Mode)
		return leanNumber{v, leanRefusal(err)}
	})
}

func TestLeanContractNumber(t *testing.T) {
	leancontract.Replay(t, "fis3/number", func(c struct{ Kind, Text string }) leanNumber {
		switch c.Kind {
		case "RATE":
			v, err := ParseRate(c.Text)
			return leanNumber{int64(v), leanRefusal(err)}
		case "QUANTITY":
			v, err := ParseQuantity(c.Text)
			return leanNumber{int64(v), leanRefusal(err)}
		}
		v, err := ParseUnitRate(c.Text)
		return leanNumber{int64(v), leanRefusal(err)}
	})
}

func TestLeanContractDate(t *testing.T) {
	leancontract.Replay(t, "fis3/date", func(c struct{ Date int }) string {
		return leanRefusal(leanDate(c.Date).check())
	})
}

func TestLeanContractTrace(t *testing.T) {
	type out struct {
		Results []int64
		Fields  []string
		Refusal string
	}
	leancontract.Replay(t, "fis3/trace", func(c struct {
		Work []struct {
			Field           string
			Sum             bool
			Terms, Divisors []int64
			Mode            Rounding
			Limit           int64
			Negative        Code
		}
	}) out {
		trace, answer := &tracer{}, out{Results: []int64{}, Fields: []string{}}
		for _, w := range c.Work {
			step := Step{Field: w.Field, Sum: w.Sum, Rounding: w.Mode}
			for _, v := range w.Terms {
				step.Terms = append(step.Terms, Term{"term", v})
			}
			for _, v := range w.Divisors {
				step.Divisors = append(step.Divisors, Term{"divisor", v})
			}
			trace.run(step, w.Limit, w.Negative)
		}
		for _, step := range trace.steps {
			if again, err := step.Replay(); err != nil || again != step.Result {
				t.Errorf("%s: the replay answers %d, %v", step.Field, again, err)
			}
			answer.Results, answer.Fields = append(answer.Results, step.Result), append(answer.Fields, step.Field)
		}
		answer.Refusal = leanRefusal(trace.err)
		return answer
	})
}

type leanEvidence struct {
	Act, Source, Reviewer string
	ReviewedOn            int `json:"reviewed_on"`
	Synthetic             bool
}

func (e leanEvidence) evidence() Evidence {
	source := map[string]string{"https": "https://example.invalid/act", "http": "http://example.invalid/act",
		"login": "https://a@example.invalid/act", "text": "act of the city"}[e.Source]
	return Evidence{Act: e.Act, Source: source, Reviewer: e.Reviewer, ReviewedOn: leanDate(e.ReviewedOn), Synthetic: e.Synthetic}
}

type leanRow struct {
	Tax                             Tax
	Jurisdiction, Subject           string
	From, Until                     int
	Rate, Less                      Rate
	Unit                            string
	UnitRate                        UnitRate `json:"unit_rate"`
	Transition                      Transition
	Deduction, Benefit, Withholding bool
	FloorExempt                     bool `json:"floor_exempt"`
	Evidence                        leanEvidence
}

func leanRates(rows []leanRow) (list []RateRow) {
	for _, r := range rows {
		list = append(list, RateRow{Tax: r.Tax, Jurisdiction: r.Jurisdiction, Subject: r.Subject,
			Period: Period{leanDate(r.From), leanDate(r.Until)}, Rate: r.Rate, Less: r.Less, Unit: r.Unit, UnitRate: r.UnitRate,
			Transition: r.Transition, Deduction: r.Deduction, Benefit: r.Benefit, Withholding: r.Withholding,
			FloorExempt: r.FloorExempt, Evidence: r.Evidence.evidence()})
	}
	return list
}

func TestLeanContractRateRow(t *testing.T) {
	leancontract.Replay(t, "fis3/rate-row", func(c struct {
		Rehearsal bool
		Row       leanRow
	}) string {
		build := NewTable
		if c.Rehearsal {
			build = NewRehearsalTable
		}
		_, err := build(Rows{Rates: leanRates([]leanRow{c.Row})})
		return leanRefusal(err)
	})
}

type leanTable struct {
	Rows      []leanRow
	Questions []struct {
		Tax                   Tax
		Jurisdiction, Subject string
		Date                  int
	}
}

func TestLeanContractRateTable(t *testing.T) {
	leancontract.Replay(t, "fis3/rate-table", func(c leanTable) (list []leanNumber) {
		table, refused := NewRehearsalTable(Rows{Rates: leanRates(c.Rows)})
		for _, q := range c.Questions {
			if refused != nil {
				list = append(list, leanNumber{0, leanRefusal(refused)})
				continue
			}
			row, err := table.rate(q.Tax, q.Jurisdiction, q.Subject, leanDate(q.Date))
			list = append(list, leanNumber{int64(row.Rate), leanRefusal(err)})
		}
		return list
	})
}

func TestLeanContractLegacy(t *testing.T) {
	leancontract.Replay(t, "fis3/legacy", func(c leanTable) (list []leanNumber) {
		table, err := NewRehearsalTable(Rows{Rates: leanRates(c.Rows)})
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range c.Questions {
			rate, _, err := table.LegacyRate(q.Tax, q.Jurisdiction, q.Subject, leanDate(q.Date))
			list = append(list, leanNumber{int64(rate), leanRefusal(err)})
		}
		return list
	})
}

type leanTaxTable struct {
	Rates   []leanRow
	Windows []struct {
		From, Until   int
		Components    []Tax
		Collection    Collection
		InTotal       bool `json:"in_total"`
		Contributions bool
	}
	Reductions []struct {
		Subject     string
		From, Until int
		CBS, IBS    Rate
	}
}

func (w leanTaxTable) table(t *testing.T) *Table {
	t.Helper()
	synthetic := Evidence{Act: "Synthetic act 1", Synthetic: true}
	rows := Rows{Rates: leanRates(w.Rates)}
	for _, x := range w.Windows {
		rows.Windows = append(rows.Windows, Window{Period{leanDate(x.From), leanDate(x.Until)}, x.Components, x.Collection,
			x.InTotal, x.Contributions, synthetic})
	}
	for _, x := range w.Reductions {
		rows.Reductions = append(rows.Reductions, Reduction{x.Subject, Period{leanDate(x.From), leanDate(x.Until)}, x.CBS, x.IBS, synthetic})
	}
	table, err := NewRehearsalTable(rows)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

type leanComponent struct {
	Tax                          Tax
	Base, Displayed, Collectible Money
	Effective                    Rate
}

type leanResult struct {
	Refusal string
	Lines   []struct {
		Net, Base  Money
		Components []leanComponent
	}
	Totals                 []Total
	Net, Document, Charged Money
}

func leanResultOf(t *testing.T, r Result, err error) (out leanResult) {
	t.Helper()
	if err != nil {
		if r.Lines != nil || r.Totals != nil || r.Trace != nil || r.Net != 0 {
			t.Errorf("a refusal carries a partial result: %+v", r)
		}
		out.Refusal = leanRefusal(err)
		return out
	}
	replay(t, r.Trace)
	for _, line := range r.Lines {
		one := struct {
			Net, Base  Money
			Components []leanComponent
		}{Net: line.Net, Base: line.Base}
		for _, c := range line.Components {
			one.Components = append(one.Components, leanComponent{c.Tax, c.Base, c.Displayed, c.Collectible, c.Effective})
		}
		out.Lines = append(out.Lines, one)
	}
	out.Totals, out.Net, out.Document, out.Charged = r.Totals, r.Net, r.DocumentTotal, r.ChargedTotal
	return out
}

func TestLeanContractOperation(t *testing.T) {
	leancontract.Replay(t, "fis3/operation", func(c struct {
		Table      leanTaxTable
		Operations []struct {
			Date        int
			State, City string
			Regime      Regime
			Duties      Duties
			Rounding    Rounding
			Lines       []Line
		}
	}) (list []leanResult) {
		table := c.Table.table(t)
		for _, o := range c.Operations {
			r, err := table.Calculate(Operation{leanDate(o.Date), o.State, o.City, o.Regime, o.Duties, o.Rounding, o.Lines})
			list = append(list, leanResultOf(t, r, err))
		}
		return list
	})
}

type leanBand struct {
	Annex          string
	From, Until    int
	Above          Money
	UpTo           Money `json:"up_to"`
	Rate           Rate
	Deduct         Money
	Shares, Excess []Share
}

func leanBands(list []leanBand) (*Table, error) {
	var rows Rows
	for _, b := range list {
		rows.Bands = append(rows.Bands, Band{b.Annex, Period{leanDate(b.From), leanDate(b.Until)}, b.Above, b.UpTo, b.Rate,
			b.Deduct, b.Shares, b.Excess, Evidence{Act: "Synthetic act 1", Synthetic: true}})
	}
	return NewRehearsalTable(rows)
}

func TestLeanContractSimplesBand(t *testing.T) {
	leancontract.Replay(t, "fis3/simples-band", func(c struct{ Bands []leanBand }) string {
		_, err := leanBands(c.Bands)
		return leanRefusal(err)
	})
}

type leanSimples struct {
	Refusal   string
	Numerator int64
	Effective Rate
	Total     Money
	Capped    bool
	Shares    []ShareAmount
}

func TestLeanContractSimples(t *testing.T) {
	leancontract.Replay(t, "fis3/simples", func(c struct {
		Bands []leanBand
		Facts []struct {
			Date              int
			Annex             string
			Trailing, Revenue Money
			Rounding          Rounding
		}
	}) (list []leanSimples) {
		table, err := leanBands(c.Bands)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range c.Facts {
			r, err := table.CalculateSimples(SimplesFacts{leanDate(f.Date), f.Annex, f.Trailing, f.Revenue, f.Rounding})
			if err == nil {
				replay(t, r.Trace)
			}
			list = append(list, leanSimples{leanRefusal(err), r.Numerator, r.Effective, r.Total, r.ISSCapped, r.Shares})
		}
		return list
	})
}

type leanService struct {
	Refusal                  string
	Deduction, Benefit, Base Money
	Rate                     Rate
	ISS, Withheld, Net       Money
	Bases                    []Money
	Document, Charged        Money
}

func TestLeanContractService(t *testing.T) {
	leancontract.Replay(t, "fis3/service", func(c struct {
		Table    leanTaxTable
		Services []struct {
			Date                         int
			Regime                       Regime
			Incidence, Code              string
			Price, Discount, Conditional Money
			Deduction, Benefit           Adjustment
			Party                        Party
			PIS, COFINS                  Money
			Withheld                     []Money
			Adjustment                   Money
			Duties                       Duties
			Rounding                     Rounding
		}
	}) (list []leanService) {
		table := c.Table.table(t)
		for _, s := range c.Services {
			r, err := table.CalculateService(Service{Date: leanDate(s.Date), Regime: s.Regime, Incidence: s.Incidence, Code: s.Code,
				Price: s.Price, UnconditionalDiscount: s.Discount, ConditionalDiscount: s.Conditional, Deduction: s.Deduction,
				Benefit: s.Benefit, ISSParty: s.Party, PIS: s.PIS, COFINS: s.COFINS,
				Withheld: Withheld{s.Withheld[0], s.Withheld[1], s.Withheld[2], s.Withheld[3], s.Withheld[4]},
				State:    "99", City: "9999999", BaseAdjustment: s.Adjustment, Duties: s.Duties, Rounding: s.Rounding})
			if err != nil {
				list = append(list, leanService{Refusal: leanRefusal(err)})
				continue
			}
			replay(t, r.Trace)
			out := leanService{"", r.Deduction, r.Benefit, r.Base, r.Rate, r.ISS, r.WithheldTotal, r.Net, nil, r.DocumentTotal, r.ChargedTotal}
			for _, line := range r.RTC.Lines {
				out.Bases = append(out.Bases, line.Base)
			}
			list = append(list, out)
		}
		return list
	})
}

type leanShares struct {
	Refusal string
	Shares  []Money
}

func TestLeanContractAllocate(t *testing.T) {
	leancontract.Replay(t, "fis3/allocate", func(c struct {
		Discount Money
		Values   []Money
	}) leanShares {
		shares, err := Allocate(c.Discount, c.Values)
		return leanShares{leanRefusal(err), shares}
	})
}

type leanDeclared struct {
	Lines    [][]Amount
	Totals   []Amount
	Document Money
}

func TestLeanContractReconcile(t *testing.T) {
	type out struct {
		Refusal     string
		Differences []Difference
	}
	leancontract.Replay(t, "fis3/reconcile", func(c struct {
		Taxes     []Tax
		Lines     [][]Amount
		Totals    []Amount
		Document  Money
		Declared  leanDeclared
		Tolerance Money
	}) out {
		expected := Result{DocumentTotal: c.Document}
		for _, line := range c.Lines {
			var one LineResult
			for _, a := range line {
				one.Components = append(one.Components, Component{Tax: a.Tax, Displayed: a.Value})
			}
			expected.Lines = append(expected.Lines, one)
		}
		for i, a := range c.Totals {
			if a.Tax != c.Taxes[i] {
				t.Fatal("the totals follow the order of the taxes")
			}
			expected.Totals = append(expected.Totals, Total{Tax: a.Tax, Displayed: a.Value})
		}
		list, err := Reconcile(expected, Declared{c.Declared.Lines, c.Declared.Totals, c.Declared.Document}, c.Tolerance)
		return out{leanRefusal(err), list}
	})
}
