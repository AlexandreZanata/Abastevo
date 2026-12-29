package tax

type Party string

const (
	Provider Party = "PROVIDER"
	Customer Party = "CUSTOMER"
)

// Adjustment is absent, an amount or a percentage, never two of them.
type Adjustment struct {
	Amount  Money
	Percent Rate
}

func (a Adjustment) present() bool { return a != Adjustment{} }

// Withheld holds declared federal amounts. This package does not derive them.
type Withheld struct{ CP, IRRF, CSLL, PIS, COFINS Money }

type Service struct {
	Date                                       Date
	Regime                                     Regime
	Incidence                                  string // City of ISS incidence, seven digits.
	Code                                       string // National service code.
	Price                                      Money
	UnconditionalDiscount, ConditionalDiscount Money
	Deduction, Benefit                         Adjustment
	ISSParty                                   Party
	PIS, COFINS                                Money // Own contributions, 2026 only.
	Withheld                                   Withheld
	State, City                                string // CBS/IBS destination.
	Subject                                    string
	BaseAdjustment                             Money // Reviewed CBS/IBS exclusion.
	Duties                                     Duties
	Rounding                                   Rounding
}

type ServiceResult struct {
	Deduction, Benefit Money
	Base               Money
	Rate               Rate
	ISS                Money
	WithheldTotal      Money
	Net                Money
	RTC                Result
	DocumentTotal      Money
	ChargedTotal       Money
	Rehearsal          bool
	Evidence           Evidence
	Trace              []Step
}

const serviceBasis = "SNNFS-e restricted Annex I 1.02, valores"

// CalculateService applies B-BR-FIS-157 and then the CBS/IBS rules.
func (t *Table) CalculateService(s Service) (ServiceResult, error) {
	if err := s.Date.check(); err != nil {
		return ServiceResult{}, err
	}
	if !digits(s.Incidence, 7) || !digits(s.Code, 6) {
		return ServiceResult{}, refuse(InvalidInput, "service")
	}
	if !s.Rounding.valid() {
		return ServiceResult{}, refuse(InvalidInput, "rounding")
	}
	if s.Regime != Ordinary {
		return ServiceResult{}, refuse(UnsupportedRegime, "regime")
	}
	if s.ISSParty != Provider && s.ISSParty != Customer {
		return ServiceResult{}, refuse(InvalidInput, "iss_party")
	}
	w := s.Withheld
	for _, amount := range []Money{s.Price, s.UnconditionalDiscount, s.ConditionalDiscount, s.Deduction.Amount,
		s.Benefit.Amount, s.PIS, s.COFINS, s.BaseAdjustment, w.CP, w.IRRF, w.CSLL, w.PIS, w.COFINS} {
		if !amount.valid() {
			return ServiceResult{}, refuse(OutOfRange, "service.amount")
		}
	}
	for _, a := range []Adjustment{s.Deduction, s.Benefit} {
		if !a.Percent.valid() || a.Amount != 0 && a.Percent != 0 {
			return ServiceResult{}, refuse(InvalidInput, "service.adjustment")
		}
	}
	// Annex I and LC 214/2025 art. 12 disagree about PIS and Cofins from 2027.
	if s.Date >= "2027-01-01" && s.PIS+s.COFINS+w.PIS+w.COFINS != 0 {
		return ServiceResult{}, refuse(ConflictingRule, "service.contributions")
	}
	row, err := t.rate(ISS, s.Incidence, s.Code, s.Date)
	if err != nil {
		return ServiceResult{}, err
	}
	switch {
	case s.Deduction.present() && !row.Deduction:
		return ServiceResult{}, refuse(NotPermitted, "deduction")
	case s.Benefit.present() && !row.Benefit:
		return ServiceResult{}, refuse(NotPermitted, "benefit")
	case s.ISSParty == Customer && !row.Withholding:
		return ServiceResult{}, refuse(NotPermitted, "withholding")
	case s.Date >= "2029-01-01" && (s.Deduction.present() || s.Benefit.present()):
		return ServiceResult{}, refuse(UnsupportedDate, "service.adjustment")
	}

	trace := &tracer{rounding: s.Rounding}
	r := ServiceResult{Rehearsal: t.rehearsal, Evidence: row.Evidence}
	discounted := trace.sum("discounted", serviceBasis, NegativeBase, Term{"price", int64(s.Price)}, Term{"discount", -int64(s.UnconditionalDiscount)})
	r.Deduction = trace.adjust("deduction", discounted, s.Deduction)
	remaining := trace.sum("deducted", serviceBasis, NegativeBase, Term{"discounted", int64(discounted)}, Term{"deduction", -int64(r.Deduction)})
	r.Benefit = trace.adjust("benefit", remaining, s.Benefit)
	r.Base = trace.sum("iss.base", serviceBasis, NegativeBase, Term{"deducted", int64(remaining)}, Term{"benefit", -int64(r.Benefit)})
	r.Rate = trace.legacy(row, s.Date)
	r.ISS = trace.percent("iss", row.Evidence.Act, r.Base, r.Rate)
	if trace.err != nil {
		return ServiceResult{}, trace.err
	}
	// Compare the exact burden, before rounding, with 2% of the full price.
	if !row.FloorExempt && (s.Deduction.present() || s.Benefit.present()) && below(r.Base, r.Rate, s.Price, 2*OnePercent) {
		return ServiceResult{}, refuse(BelowISSFloor, "iss")
	}
	withheldISS := Money(0)
	if s.ISSParty == Customer {
		withheldISS = r.ISS
	}
	r.WithheldTotal = trace.sum("withheld", serviceBasis, InvalidInput, Term{"cp", int64(w.CP)}, Term{"irrf", int64(w.IRRF)},
		Term{"csll", int64(w.CSLL)}, Term{"pis", int64(w.PIS)}, Term{"cofins", int64(w.COFINS)}, Term{"iss", int64(withheldISS)})
	r.Net = trace.sum("net", serviceBasis, NegativeNet, Term{"discounted", int64(discounted)},
		Term{"conditional_discount", -int64(s.ConditionalDiscount)}, Term{"withheld", -int64(r.WithheldTotal)})
	if trace.err != nil {
		return ServiceResult{}, trace.err
	}
	r.RTC, err = t.Calculate(Operation{Date: s.Date, State: s.State, City: s.City, Regime: s.Regime, Duties: s.Duties, Rounding: s.Rounding,
		Lines: []Line{{Treatment: OnValue, Subject: s.Subject, Price: s.Price, Discount: s.UnconditionalDiscount,
			Adjustment: s.BaseAdjustment, ISS: r.ISS, PIS: s.PIS, COFINS: s.COFINS}}})
	if err != nil {
		return ServiceResult{}, err
	}
	// The layout adds the taxes to the net value, which excludes withholding.
	r.DocumentTotal = trace.sum("document_total", serviceBasis, InvalidInput, Term{"net", int64(r.Net)},
		Term{"taxes", int64(r.RTC.DocumentTotal - r.RTC.Net)})
	r.ChargedTotal = trace.sum("charged_total", serviceBasis, InvalidInput, Term{"net", int64(r.Net)},
		Term{"taxes", int64(r.RTC.ChargedTotal - r.RTC.Net)})
	if trace.err != nil {
		return ServiceResult{}, trace.err
	}
	r.Trace = trace.steps
	return r, nil
}

func (t *tracer) adjust(field string, base Money, a Adjustment) Money {
	if a.Percent != 0 {
		return t.percent(field, serviceBasis, base, a.Percent)
	}
	return t.sum(field, serviceBasis, InvalidInput, Term{"amount", int64(a.Amount)})
}
