package tax

import (
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const seed = 20261229

func refusedWith(err error, code Code) bool {
	var refusal *Refusal
	return errors.As(err, &refusal) && refusal.Code == code
}

func amount(r *rand.Rand) Money {
	limits := []int64{10, 1_000, 1_000_000, 10_000_000_000}
	return Money(r.Int64N(limits[r.IntN(len(limits))]))
}

// Sums, bounds, collection and replay hold for generated operations.
func TestOperationProperties(t *testing.T) {
	table, r := rehearsal(t), rand.New(rand.NewPCG(seed, 1))
	dates := []Date{"2026-01-01", "2026-12-31", "2027-01-01", "2027-02-28", "2027-03-01", "2027-12-31"}
	modes := []Rounding{HalfUp, HalfEven, Down}
	for range 4000 {
		op := Operation{Date: dates[r.IntN(len(dates))], State: "99", City: "9999999", Regime: Ordinary, Rounding: modes[r.IntN(3)]}
		if op.Date < "2027" {
			op.Duties = []Duties{DutiesMet, DutiesNotMet}[r.IntN(2)]
		}
		for range 1 + r.IntN(5) {
			line := Line{Treatment: OnValue, Subject: []string{"", "SYNTH-60", "SYNTH-100"}[r.IntN(3)], Price: amount(r), Additions: amount(r)}
			net := line.Price + line.Additions
			line.Discount = Money(r.Int64N(int64(net) + 1))
			line.ICMS = Money(r.Int64N(int64(net-line.Discount) + 1))
			op.Lines = append(op.Lines, line)
		}
		got, err := table.Calculate(op)
		if err != nil {
			t.Fatalf("%+v: %v", op, err)
		}
		again, _ := table.Calculate(op)
		if again.DocumentTotal != got.DocumentTotal || len(again.Trace) != len(got.Trace) || !got.Rehearsal {
			t.Fatal("calculation is not reproducible or lost its rehearsal mark")
		}
		replay(t, got.Trace)
		displayed, collectible, net := Money(0), Money(0), Money(0)
		for j, total := range got.Totals {
			sum := Money(0)
			for i, line := range got.Lines {
				x := line.Components[j]
				if x.Displayed < 0 || x.Displayed > x.Base || x.Collectible != 0 && x.Collectible != x.Displayed || line.Base < 0 || line.Base > line.Net {
					t.Fatalf("line %d outside its bounds: %+v", i+1, x)
				}
				// The rounded value stays within one centavo of the fraction.
				fraction := new(big.Int).Mul(big.NewInt(int64(x.Base)), big.NewInt(int64(x.Effective)))
				gap := new(big.Int).Sub(new(big.Int).Mul(big.NewInt(int64(x.Displayed)), big.NewInt(int64(Whole))), fraction)
				if gap.CmpAbs(big.NewInt(int64(Whole))) >= 0 {
					t.Fatalf("rounding moved more than one centavo: %+v", x)
				}
				sum += x.Displayed
			}
			if sum != total.Displayed || total.Collectible > total.Displayed {
				t.Fatalf("total %+v differs from its lines %d", total, sum)
			}
			displayed += total.Displayed
			collectible += total.Collectible
		}
		for _, line := range got.Lines {
			net += line.Net
		}
		document, charged := net+displayed, net+collectible
		if op.Date < "2027" {
			document, charged = net, net
		}
		if net != got.Net || got.DocumentTotal != document || got.ChargedTotal != charged {
			t.Fatalf("document totals do not reconcile: %+v", got)
		}
		if op.Date >= "2027-01-01" && op.Date <= "2027-02-28" && collectible != 0 {
			t.Fatal("a display-only window collected tax")
		}
	}
}

func TestServiceProperties(t *testing.T) {
	table, r := rehearsal(t), rand.New(rand.NewPCG(seed, 2))
	refused := 0
	for range 4000 {
		price := amount(r) + 1
		s := Service{Date: "2027-03-01", Regime: Ordinary, Incidence: "9999999", Code: "140101", Price: price, State: "99", City: "9999999",
			UnconditionalDiscount: Money(r.Int64N(int64(price))), Deduction: Adjustment{Percent: Rate(r.Int64N(int64(Whole)))},
			ISSParty: []Party{Provider, Customer}[r.IntN(2)], Rounding: HalfUp}
		got, err := table.CalculateService(s)
		if refusedWith(err, BelowISSFloor) {
			refused++
			continue
		}
		if err != nil {
			t.Fatalf("%+v: %v", s, err)
		}
		if got.Base+got.Deduction+got.Benefit+s.UnconditionalDiscount != price || got.ISS > got.Base ||
			got.Net+got.WithheldTotal+s.UnconditionalDiscount != price || (s.ISSParty == Provider) != (got.WithheldTotal == 0) && got.ISS != 0 {
			t.Fatalf("service parts do not reconcile: %+v", got)
		}
		if got.RTC.Lines[0].Base != price-s.UnconditionalDiscount-got.ISS {
			t.Fatal("ISS stayed in the CBS/IBS base")
		}
	}
	if refused == 0 || refused == 4000 {
		t.Fatalf("the ISS floor was not exercised on both sides: %d", refused)
	}
}

// B-BR-FIS-157. Before the steps of 2029 the word ADJUSTED moves no floor.
// After them the floor is the step of 2 per cent, on the first day of the row.
func TestCityRateFloor(t *testing.T) {
	for _, c := range []struct {
		transition Transition
		from       Date
		floor      Rate
	}{
		{Statutory, "2026-01-01", 2_000_000}, {Statutory, "2029-01-01", 2_000_000}, {Statutory, "2030-01-01", 2_000_000},
		{Adjusted, "2025-01-01", 2_000_000}, {Adjusted, "2026-01-01", 2_000_000}, {Adjusted, "2028-12-31", 2_000_000},
		{Adjusted, "2029-01-01", 1_800_000}, {Adjusted, "2029-12-31", 1_800_000}, {Adjusted, "2030-01-01", 1_600_000},
		{Adjusted, "2031-01-01", 2_000_000},
	} {
		row := RateRow{Tax: ISS, Jurisdiction: "9999999", Subject: "140101", Period: Period{c.from, "2031-12-31"}, Transition: c.transition}
		for rate, want := range map[Rate]bool{0: false, c.floor - 1: false, c.floor: true, 5_000_000: true, 5_000_001: false} {
			row.Rate = rate
			if row.FloorExempt = false; row.valid() != want {
				t.Errorf("%s from %s: a rate of %d gave %v", c.transition, c.from, rate, !want)
			}
			if row.FloorExempt = true; row.valid() != (rate <= 5_000_000) {
				t.Errorf("%s from %s: the exemption of %d was not applied", c.transition, c.from, rate)
			}
		}
	}
}

func TestSimplesProperties(t *testing.T) {
	table, r := rehearsal(t), rand.New(rand.NewPCG(seed, 3))
	capped := 0
	for range 6000 {
		facts := SimplesFacts{Date: "2026-12-31", Annex: []string{"I", "III"}[r.IntN(2)], Trailing: 1 + Money(r.Int64N(int64(sublimit))),
			Revenue: amount(r), Rounding: []Rounding{HalfUp, HalfEven, Down}[r.IntN(3)]}
		got, err := table.CalculateSimples(facts)
		if err != nil {
			t.Fatalf("%+v: %v", facts, err)
		}
		sum := Money(0)
		for _, share := range got.Shares {
			if share.Amount < 0 {
				t.Fatalf("negative share: %+v", got)
			}
			if share.Tax == ISS && int64(share.Amount)*20 > int64(facts.Revenue)+20 {
				t.Fatalf("ISS above 5%%: %+v", got)
			}
			sum += share.Amount
		}
		if sum != got.Total || got.Effective > got.Nominal || got.Total > facts.Revenue {
			t.Fatalf("shares or bounds failed: %+v", got)
		}
		if got.ISSCapped {
			capped++
		}
	}
	if capped == 0 {
		t.Fatal("the ISS cap was never reached")
	}
}

// The largest share absorbs the difference even for the smallest payments.
func TestSmallSimplesPaymentsHaveNoNegativeShare(t *testing.T) {
	table := rehearsal(t)
	for _, annex := range []string{"I", "III"} {
		for _, trailing := range []Money{1, 18_000_001, 100_000_000, sublimit} {
			for _, mode := range []Rounding{HalfUp, HalfEven, Down} {
				for revenue := range Money(1500) {
					if _, err := table.CalculateSimples(SimplesFacts{"2026-12-31", annex, trailing, revenue, mode}); err != nil {
						t.Fatalf("annex %s, %d, %d, %s: %v", annex, trailing, revenue, mode, err)
					}
				}
			}
		}
	}
}

func TestAllocationProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(seed, 4))
	for range 6000 {
		values, total := make([]Money, 1+r.IntN(12)), Money(0)
		for i := range values {
			values[i] = amount(r)
			total += values[i]
		}
		discount := Money(r.Int64N(int64(total) + 1))
		got, err := Allocate(discount, values)
		if err != nil {
			t.Fatal(err)
		}
		sum := Money(0)
		for i, share := range got {
			if share < 0 || share > values[i] {
				t.Fatalf("%d of %v gave %v", discount, values, got)
			}
			sum += share
		}
		if sum != discount {
			t.Fatalf("allocated %d of %d", sum, discount)
		}
	}
}

func TestReconcileNeverChangesInput(t *testing.T) {
	table := rehearsal(t)
	expected, err := table.Calculate(Operation{Date: "2027-03-01", State: "99", City: "9999999", Regime: Ordinary, Rounding: HalfUp,
		Lines: []Line{{Treatment: OnValue, Price: 100_000}}})
	if err != nil {
		t.Fatal(err)
	}
	good := []Amount{{CBS, 10_400}, {IBSState, 50}, {IBSCity, 50}}
	declared := Declared{Lines: [][]Amount{slices.Clone(good)}, Totals: slices.Clone(good), DocumentTotal: 110_500}
	declared.Lines[0][0].Value = 10_399
	got, err := Reconcile(expected, declared, 0)
	if err != nil || len(got) != 2 || got[0].Tolerated || declared.Lines[0][0].Value != 10_399 {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, value := range []Money{-1, MaxMoney + 1, math.MaxInt64} {
		declared.Totals[0].Value = value
		if _, err := Reconcile(expected, declared, 0); !refusedWith(err, OutOfRange) {
			t.Fatalf("accepted %d: %v", value, err)
		}
	}
	declared.Totals = []Amount{{CBS, 10_400}, {CBS, 10_400}, {IBSCity, 50}}
	if _, err := Reconcile(expected, declared, 0); !refusedWith(err, MissingComponent) {
		t.Fatalf("accepted a repeated tax: %v", err)
	}
}

func TestExtremeIntegersAreRefused(t *testing.T) {
	table := rehearsal(t)
	for _, value := range []Money{math.MinInt64, -1, MaxMoney + 1, math.MaxInt64} {
		base := Operation{Date: "2027-03-01", State: "99", City: "9999999", Regime: Ordinary, Rounding: HalfUp}
		for i := range 8 {
			line := Line{Treatment: OnValue}
			*[]*Money{&line.Price, &line.Additions, &line.Discount, &line.Adjustment, &line.ICMS, &line.ISS, &line.PIS, &line.COFINS}[i] = value
			op := base
			op.Lines = []Line{line}
			if _, err := table.Calculate(op); !refusedWith(err, OutOfRange) {
				t.Fatalf("field %d accepted %d: %v", i, value, err)
			}
		}
		if _, err := table.CalculateService(Service{Date: "2027-03-01", Regime: Ordinary, Incidence: "9999999", Code: "140101", ISSParty: Provider,
			Rounding: HalfUp, Price: value}); !refusedWith(err, OutOfRange) {
			t.Fatal(err)
		}
		if _, err := table.CalculateSimples(SimplesFacts{Date: "2026-12-31", Annex: "I", Trailing: 1, Revenue: value, Rounding: HalfUp}); !refusedWith(err, OutOfRange) {
			t.Fatal(err)
		}
	}
	for _, q := range []Quantity{-1, MaxQuantity + 1, math.MaxInt64} {
		if _, err := table.Calculate(Operation{Date: "2027-03-01", State: "99", City: "9999999", Regime: Ordinary, Rounding: HalfUp,
			Lines: []Line{{Treatment: FuelTaxable, Subject: "SYNTH-FUEL", Unit: "L", Price: 1, Quantity: q}}}); err == nil {
			t.Fatalf("accepted quantity %d", q)
		}
	}
	// A product above int64 is refused by the exact division.
	if _, err := (Step{Terms: []Term{{"a", math.MaxInt64}, {"b", 2}}, Rounding: Down}).Replay(); !refusedWith(err, OutOfRange) {
		t.Fatal(err)
	}
}

func TestTableIsImmutableAndEmptyByDefault(t *testing.T) {
	rows, _ := loadVectors(t, "tax-v1.json")
	table, err := NewRehearsalTable(rows)
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows.Rates {
		rows.Rates[i].Rate = Whole
	}
	for i := range rows.Windows {
		rows.Windows[i].Components[0] = IBSCity
	}
	for i := range rows.Bands {
		rows.Bands[i].Shares[0].Rate = 0
	}
	op := Operation{Date: "2027-03-01", State: "99", City: "9999999", Regime: Ordinary, Rounding: HalfUp, Lines: []Line{{Treatment: OnValue, Price: 100_000}}}
	got, err := table.Calculate(op)
	if err != nil || got.DocumentTotal != 110_500 || got.Totals[0].Tax != CBS {
		t.Fatalf("the table changed with its input: %+v, %v", got, err)
	}
	if _, err := table.CalculateSimples(SimplesFacts{Date: "2026-12-31", Annex: "I", Trailing: 1, Revenue: 100, Rounding: HalfUp}); err != nil {
		t.Fatal(err)
	}
	if _, err := new(Table).Calculate(op); !refusedWith(err, NoWindow) {
		t.Fatalf("an empty table calculated: %v", err)
	}
}

func TestRefusalCarriesNoAmount(t *testing.T) {
	_, err := rehearsal(t).Calculate(Operation{Date: "2027-03-01", State: "99", City: "9999999", Regime: Ordinary, Rounding: HalfUp,
		Lines: []Line{{Treatment: OnValue, Price: 123_456, Discount: 987_654}}})
	if err == nil || strings.ContainsAny(err.Error(), "0123456789") {
		t.Fatal(err)
	}
}
