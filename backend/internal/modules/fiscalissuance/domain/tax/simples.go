package tax

import (
	"math/big"
	"slices"
)

// below compares base × rate with other × floor without overflow.
func below(base Money, rate Rate, other Money, floor Rate) bool {
	left := new(big.Int).Mul(big.NewInt(int64(base)), big.NewInt(int64(rate)))
	right := new(big.Int).Mul(big.NewInt(int64(other)), big.NewInt(int64(floor)))
	return left.Cmp(right) < 0
}

// LC 123/2006 art. 19 §4 and art. 13-A. Above it, ICMS and ISS leave the
// single payment.
const sublimit Money = 360_000_000

type SimplesFacts struct {
	Date     Date
	Annex    string
	Trailing Money // Gross revenue in the preceding twelve months.
	Revenue  Money // Revenue in the month under this annex.
	Rounding Rounding
}

type ShareAmount struct {
	Tax    Tax
	Amount Money
}

// SimplesResult keeps the exact effective rate as Numerator over Denominator.
// Effective is that value rounded to six decimals for display.
type SimplesResult struct {
	Nominal                Rate
	Numerator, Denominator int64
	Effective              Rate
	Total                  Money
	Shares                 []ShareAmount
	ISSCapped              bool
	Rehearsal              bool
	Evidence               Evidence
	Trace                  []Step
}

// CalculateSimples applies B-BR-FIS-156.
func (t *Table) CalculateSimples(f SimplesFacts) (SimplesResult, error) {
	if err := f.Date.check(); err != nil {
		return SimplesResult{}, err
	}
	if !f.Rounding.valid() {
		return SimplesResult{}, refuse(InvalidInput, "rounding")
	}
	if !f.Trailing.valid() || !f.Revenue.valid() {
		return SimplesResult{}, refuse(OutOfRange, "revenue")
	}
	if f.Trailing == 0 {
		return SimplesResult{}, refuse(StartOfActivity, "trailing")
	}
	if f.Trailing > sublimit {
		return SimplesResult{}, refuse(AboveSublimit, "trailing")
	}
	var band *Band
	for i := range t.rows.Bands {
		row := &t.rows.Bands[i]
		if row.Annex == f.Annex && row.Period.contains(f.Date) && f.Trailing > row.Above && f.Trailing <= row.UpTo {
			band = row
		}
	}
	if band == nil {
		return SimplesResult{}, refuse(NoBand, "trailing")
	}

	basis := band.Evidence.Act
	r := SimplesResult{Nominal: band.Rate, Denominator: int64(f.Trailing) * int64(Whole), Rehearsal: t.rehearsal, Evidence: band.Evidence}
	trace := &tracer{rounding: f.Rounding}
	gross := trace.run(Step{Field: "effective.gross", Terms: []Term{{"trailing", int64(f.Trailing)}, {"rate", int64(band.Rate)}},
		Rounding: exact, Basis: basis}, 1<<62, InvalidInput)
	deducted := trace.run(Step{Field: "effective.deduction", Terms: []Term{{"deduction", int64(band.Deduct)}, {"whole", int64(Whole)}},
		Rounding: exact, Basis: basis}, 1<<62, InvalidInput)
	r.Numerator = trace.run(Step{Field: "effective.numerator", Sum: true, Terms: []Term{{"gross", gross}, {"deduction", -deducted}}, Basis: basis}, 1<<62, NegativeBase)
	if trace.err == nil && r.Numerator == 0 {
		return SimplesResult{}, refuse(NegativeBase, "effective.numerator")
	}
	scale := []Term{{"trailing", int64(f.Trailing)}, {"whole", int64(Whole)}}
	r.Effective = Rate(trace.run(Step{Field: "effective", Terms: []Term{{"numerator", r.Numerator}},
		Divisors: scale[:1], Rounding: f.Rounding, Basis: basis}, int64(Whole), InvalidInput))
	r.Total = Money(trace.run(Step{Field: "total", Terms: []Term{{"revenue", int64(f.Revenue)}, {"numerator", r.Numerator}},
		Divisors: scale, Rounding: f.Rounding, Basis: basis}, int64(MaxMoney), InvalidInput))
	if trace.err != nil {
		return SimplesResult{}, trace.err
	}
	if err := r.divide(trace, f, band, scale); err != nil {
		return SimplesResult{}, err
	}
	r.Trace = trace.steps
	return r, nil
}

func (r *SimplesResult) divide(trace *tracer, f SimplesFacts, band *Band, scale []Term) error {
	// Cap when numerator × ISS share exceeds 5% of the denominator.
	numerator, shares := r.Numerator, band.Shares
	for _, share := range band.Shares {
		if share.Tax != ISS {
			continue
		}
		left := new(big.Int).Mul(big.NewInt(r.Numerator), big.NewInt(int64(share.Rate)))
		right := new(big.Int).Mul(big.NewInt(r.Denominator), big.NewInt(int64(5*OnePercent)))
		r.ISSCapped = left.Cmp(right) > 0
	}
	if r.ISSCapped {
		if len(band.Excess) == 0 {
			return refuse(NoRate, "iss_excess")
		}
		shares = band.Excess
		numerator = trace.run(Step{Field: "iss.excess", Sum: true, Basis: band.Evidence.Act, Terms: []Term{{"numerator", r.Numerator},
			{"iss", -int64(f.Trailing) * int64(5*OnePercent)}}}, 1<<62, NegativeBase)
	}
	// Capped ISS is fixed, so the difference goes to the largest excess share.
	top := shares[0]
	for _, share := range shares {
		if share.Rate > top.Rate {
			top = share
		}
	}
	largest := slices.IndexFunc(band.Shares, func(s Share) bool { return s.Tax == top.Tax })
	remainder := []Term{{"total", int64(r.Total)}}
	r.Shares = make([]ShareAmount, len(band.Shares))
	for i, own := range band.Shares {
		r.Shares[i].Tax = own.Tax
		if i == largest {
			continue
		}
		field := "share." + string(own.Tax)
		if r.ISSCapped && own.Tax == ISS {
			r.Shares[i].Amount = trace.percent(field, band.Evidence.Act, f.Revenue, 5*OnePercent)
		} else {
			var rate Rate
			for _, share := range shares {
				if share.Tax == own.Tax {
					rate = share.Rate
				}
			}
			r.Shares[i].Amount = Money(trace.run(Step{Field: field, Basis: band.Evidence.Act, Rounding: f.Rounding,
				Terms:    []Term{{"revenue", int64(f.Revenue)}, {"numerator", numerator}, {"share", int64(rate)}},
				Divisors: append(scale[:2:2], Term{"whole", int64(Whole)})}, int64(MaxMoney), InvalidInput))
		}
		remainder = append(remainder, Term{field, -int64(r.Shares[i].Amount)})
	}
	r.Shares[largest].Amount = trace.sum("share."+string(band.Shares[largest].Tax), band.Evidence.Act, NegativeBase, remainder...)
	return trace.err
}
