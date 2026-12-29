package tax

type Regime string

const (
	Ordinary Regime = "ORDINARY"
	Simples  Regime = "SIMPLES"
)

type Treatment string

const (
	OnValue Treatment = "ON_VALUE"
	// FuelTaxable is the stage at which the specific fuel regime applies.
	FuelTaxable Treatment = "FUEL_TAXABLE"
	// FuelResale follows a stage already taxed.
	FuelResale Treatment = "FUEL_RESALE"
)

// Duties states whether the 2026 ancillary duties were met. It is needed
// only in a conditional window (LC 214/2025, art. 348 §1).
type Duties string

const (
	DutiesMet    Duties = "MET"
	DutiesNotMet Duties = "NOT_MET"
)

// Line holds reviewed facts. Price excludes CBS and IBS.
type Line struct {
	Treatment  Treatment
	Subject    string
	Price      Money
	Additions  Money // Freight, insurance and other amounts charged.
	Discount   Money // Unconditional only.
	Adjustment Money // Other reviewed exclusion from the CBS/IBS base.
	ICMS, ISS  Money
	PIS        Money
	COFINS     Money
	Quantity   Quantity // Approved tax quantity, fuel only.
	Unit       string
}

type Operation struct {
	Date     Date
	State    string // Destination, two digits.
	City     string // Destination, seven digits.
	Regime   Regime
	Duties   Duties
	Rounding Rounding
	Lines    []Line
}

// Component keeps displayed tax apart from collectible tax.
type Component struct {
	Tax         Tax
	Base        Money
	Nominal     Rate
	Reduction   Rate
	Effective   Rate
	Quantity    Quantity
	Unit        string
	UnitRate    UnitRate
	Displayed   Money
	Collectible Money
	Evidence    Evidence
}

type LineResult struct {
	Net        Money // Price charged before CBS and IBS.
	Base       Money
	Components []Component
}

type Total struct {
	Tax                    Tax
	Displayed, Collectible Money
}

type Result struct {
	Lines      []LineResult
	Totals     []Total
	Collection Collection
	Net        Money
	// DocumentTotal follows the layout. ChargedTotal adds only collectible
	// CBS and IBS. Neither is an instruction to charge.
	DocumentTotal Money
	ChargedTotal  Money
	Rehearsal     bool
	Trace         []Step
}

const maxLines = 990

// Calculate applies B-BR-FIS-152 through 154 or returns one refusal.
func (t *Table) Calculate(op Operation) (Result, error) {
	if err := op.Date.check(); err != nil {
		return Result{}, err
	}
	if !digits(op.State, 2) || !digits(op.City, 7) || op.City[:2] != op.State {
		return Result{}, refuse(InvalidInput, "destination")
	}
	if !op.Rounding.valid() {
		return Result{}, refuse(InvalidInput, "rounding")
	}
	if op.Regime != Ordinary {
		return Result{}, refuse(UnsupportedRegime, "regime")
	}
	if len(op.Lines) == 0 || len(op.Lines) > maxLines {
		return Result{}, refuse(InvalidInput, "lines")
	}
	window, err := t.window(op.Date)
	if err != nil {
		return Result{}, err
	}
	due, err := window.due(op.Duties)
	if err != nil {
		return Result{}, err
	}
	result := Result{Collection: window.Collection, Rehearsal: t.rehearsal}
	trace := &tracer{rounding: op.Rounding}
	for i, line := range op.Lines {
		trace.line = i + 1
		calculated, err := t.line(trace, op, window, due, line)
		if err != nil {
			return Result{}, err
		}
		result.Lines = append(result.Lines, calculated)
	}
	trace.line = 0
	result.totals(trace, window)
	if trace.err != nil {
		return Result{}, trace.err
	}
	result.Trace = trace.steps
	return result, nil
}

func (w Window) due(duties Duties) (bool, error) {
	if w.Collection != Conditional {
		if duties != "" {
			return false, refuse(InvalidInput, "duties")
		}
		return w.Collection == Collectible, nil
	}
	if duties != DutiesMet && duties != DutiesNotMet {
		return false, refuse(UndecidedCollection, "duties")
	}
	return duties == DutiesNotMet, nil
}

const baseBasis = "LC 214/2025, art. 12"

func (t *Table) line(trace *tracer, op Operation, window Window, due bool, line Line) (LineResult, error) {
	for _, amount := range []Money{line.Price, line.Additions, line.Discount, line.Adjustment, line.ICMS, line.ISS, line.PIS, line.COFINS} {
		if !amount.valid() {
			return LineResult{}, refuse(OutOfRange, "line.amount")
		}
	}
	if line.Subject != "" && !label(line.Subject, 40) {
		return LineResult{}, refuse(InvalidInput, "line.subject")
	}
	legacy := line.ICMS+line.ISS+line.PIS+line.COFINS+line.Adjustment != 0
	switch line.Treatment {
	case OnValue:
		if line.Quantity != 0 || line.Unit != "" {
			return LineResult{}, refuse(InvalidInput, "line.quantity")
		}
	case FuelTaxable:
		// LC 214/2025 art. 348 III b excludes fuel in 2026. From 2029 its IBS
		// is specific and needs rules that this package does not have.
		if op.Date < "2027-01-01" || op.Date > "2028-12-31" {
			return LineResult{}, refuse(UnsupportedDate, "line.treatment")
		}
		if line.Quantity <= 0 || !line.Quantity.valid() || line.Unit == "" {
			return LineResult{}, refuse(InvalidInput, "line.quantity")
		}
		if legacy {
			return LineResult{}, refuse(ConflictingRule, "line.base")
		}
	case FuelResale:
		return LineResult{}, refuse(TaxedUpstream, "line.treatment")
	default:
		return LineResult{}, refuse(UnsupportedTreatment, "line.treatment")
	}
	if !window.Contributions && (line.PIS != 0 || line.COFINS != 0) {
		return LineResult{}, refuse(ConflictingRule, "line.contributions")
	}

	result := LineResult{}
	result.Net = trace.sum("net", baseBasis, NegativeBase, Term{"price", int64(line.Price)},
		Term{"additions", int64(line.Additions)}, Term{"discount", -int64(line.Discount)})
	result.Base = trace.sum("base", baseBasis, NegativeBase, Term{"net", int64(result.Net)},
		Term{"adjustment", -int64(line.Adjustment)}, Term{"icms", -int64(line.ICMS)}, Term{"iss", -int64(line.ISS)},
		Term{"pis", -int64(line.PIS)}, Term{"cofins", -int64(line.COFINS)})
	if trace.err != nil {
		return LineResult{}, trace.err
	}

	var reduction Reduction
	if line.Treatment == OnValue {
		var err error
		if reduction, err = t.reduction(line.Subject, op.Date); err != nil {
			return LineResult{}, err
		}
	}
	for _, tax := range window.Components {
		component, err := t.component(trace, op, line, result.Base, tax, reduction)
		if err != nil {
			return LineResult{}, err
		}
		if due {
			component.Collectible = component.Displayed
		}
		result.Components = append(result.Components, component)
	}
	return result, trace.err
}

func (t *Table) component(trace *tracer, op Operation, line Line, base Money, tax Tax, reduction Reduction) (Component, error) {
	jurisdiction, subject, less := allBrazil, "", reduction.CBS
	switch {
	case tax == IBSState:
		jurisdiction, less = op.State, reduction.IBS
	case tax == IBSCity:
		jurisdiction, less = op.City, reduction.IBS
	case line.Treatment == FuelTaxable:
		subject = line.Subject
		if subject == "" {
			return Component{}, refuse(NoRate, string(tax))
		}
	}
	row, err := t.rate(tax, jurisdiction, subject, op.Date)
	if err != nil {
		return Component{}, err
	}
	component := Component{Tax: tax, Base: base, Evidence: row.Evidence}
	field, basis := string(tax), row.Evidence.Act
	if tax == CBS && line.Treatment == FuelTaxable {
		if row.Unit != line.Unit {
			return Component{}, refuse(UnitMismatch, "line.unit")
		}
		component.Quantity, component.Unit, component.UnitRate = line.Quantity, row.Unit, row.UnitRate
		// Four quantity decimals and six rate decimals, less two for centavos.
		component.Displayed = Money(trace.run(Step{Field: field, Terms: []Term{{"quantity", int64(line.Quantity)}, {"unit_rate", int64(row.UnitRate)}},
			Divisors: []Term{{"scale", 100_000_000}}, Rounding: op.Rounding, Basis: basis}, int64(MaxMoney), InvalidInput))
		return component, trace.err
	}
	component.Nominal = Rate(trace.sum(field+".nominal", basis, InvalidInput, Term{"rate", int64(row.Rate)}, Term{"less", -int64(row.Less)}))
	component.Reduction = less
	if less != 0 || reduction.Subject != "" {
		basis = reduction.Evidence.Act
	}
	component.Effective = trace.scale(field+".effective", basis, component.Nominal, int64(Whole-less), int64(Whole))
	component.Displayed = trace.percent(field, row.Evidence.Act, base, component.Effective)
	return component, trace.err
}

func (r *Result) totals(trace *tracer, window Window) {
	var nets, document, charged []Term
	for _, line := range r.Lines {
		nets = append(nets, Term{"line", int64(line.Net)})
	}
	r.Net = trace.sum("net", baseBasis, InvalidInput, nets...)
	document = append(document, Term{"net", int64(r.Net)})
	charged = append(charged, Term{"net", int64(r.Net)})
	for i, tax := range window.Components {
		var displayed, collectible []Term
		for _, line := range r.Lines {
			displayed = append(displayed, Term{"line", int64(line.Components[i].Displayed)})
			collectible = append(collectible, Term{"line", int64(line.Components[i].Collectible)})
		}
		basis := window.Evidence.Act
		total := Total{Tax: tax,
			Displayed:   trace.sum(string(tax)+".displayed", basis, InvalidInput, displayed...),
			Collectible: trace.sum(string(tax)+".collectible", basis, InvalidInput, collectible...)}
		r.Totals = append(r.Totals, total)
		if window.InTotal {
			document = append(document, Term{string(tax), int64(total.Displayed)})
			charged = append(charged, Term{string(tax), int64(total.Collectible)})
		}
	}
	r.DocumentTotal = trace.sum("document_total", window.Evidence.Act, InvalidInput, document...)
	r.ChargedTotal = trace.sum("charged_total", window.Evidence.Act, InvalidInput, charged...)
}
