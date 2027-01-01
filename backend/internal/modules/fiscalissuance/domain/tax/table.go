package tax

import (
	"net/url"
	"slices"
	"strings"
	"unicode"
)

type Tax string

const (
	CBS       Tax = "CBS"
	IBSState  Tax = "IBS_STATE"
	IBSCity   Tax = "IBS_CITY"
	ISS       Tax = "ISS"
	ICMS      Tax = "ICMS"
	IRPJ      Tax = "IRPJ"
	CSLL      Tax = "CSLL"
	COFINS    Tax = "COFINS"
	PISPasep  Tax = "PIS_PASEP"
	CPP       Tax = "CPP"
	allBrazil     = "BR"
)

// Evidence supports one table entry. Synthetic entries only rehearse logic.
type Evidence struct {
	Act, Source, Reviewer string
	ReviewedOn            Date
	Synthetic             bool
}

func (e Evidence) check(rehearsal bool, field string) error {
	if !label(e.Act, 200) {
		return refuse(InvalidInput, field+".act")
	}
	if e.Synthetic {
		if e.Reviewer != "" || e.ReviewedOn != "" || e.Source != "" && !link(e.Source) {
			return refuse(InvalidInput, field+".evidence")
		}
		if !rehearsal {
			return refuse(Unreviewed, field+".evidence")
		}
		return nil
	}
	if !link(e.Source) || !label(e.Reviewer, 120) || !e.ReviewedOn.valid() {
		return refuse(Unreviewed, field+".evidence")
	}
	return nil
}

func label(text string, limit int) bool {
	if text == "" || len(text) > limit || strings.TrimSpace(text) != text {
		return false
	}
	for _, r := range text {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func link(text string) bool {
	u, err := url.Parse(text)
	return err == nil && len(text) <= 500 && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// Period is inclusive at both ends.
type Period struct{ From, Until Date }

func (p Period) valid() bool            { return p.From.valid() && p.Until.valid() && p.From <= p.Until }
func (p Period) contains(d Date) bool   { return p.From <= d && d <= p.Until }
func (p Period) overlaps(o Period) bool { return p.From <= o.Until && o.From <= p.Until }

// Transition states whether an ICMS or ISS rate already contains the
// reduction that begins in 2029.
type Transition string

const (
	Statutory Transition = "STATUTORY"
	Adjusted  Transition = "ADJUSTED"
)

// RateRow is a percentage or, when Unit is present, an amount per unit.
type RateRow struct {
	Tax          Tax
	Jurisdiction string // BR, a two-digit state or a seven-digit IBGE city.
	Subject      string // Empty for the ordinary rate, otherwise a reviewed code.
	Period       Period
	Rate         Rate
	Less         Rate // Percentage points deducted by the cited act.
	Unit         string
	UnitRate     UnitRate
	Transition   Transition // ICMS and ISS only.
	// Municipal parameters, ISS only.
	Deduction, Benefit, Withholding, FloorExempt bool
	Evidence                                     Evidence
}

// Reduction applies to CBS and IBS for one exact reviewed subject.
type Reduction struct {
	Subject  string
	Period   Period
	CBS, IBS Rate
	Evidence Evidence
}

type Collection string

const (
	Conditional Collection = "CONDITIONAL"
	DisplayOnly Collection = "DISPLAY_ONLY"
	Collectible Collection = "COLLECTIBLE"
)

// Window decides which CBS/IBS components exist and whether they are due.
type Window struct {
	Period        Period
	Components    []Tax
	Collection    Collection
	InTotal       bool // Components enter the document total.
	Contributions bool // PIS and Cofins still apply.
	Evidence      Evidence
}

type Share struct {
	Tax  Tax
	Rate Rate
}

// Band is one Simples revenue band. Above is exclusive, UpTo inclusive.
// Excess holds the annex shares used after ISS reaches 5%.
type Band struct {
	Annex       string
	Period      Period
	Above, UpTo Money
	Rate        Rate
	Deduct      Money
	Shares      []Share
	Excess      []Share
	Evidence    Evidence
}

type Rows struct {
	Rates      []RateRow
	Reductions []Reduction
	Windows    []Window
	Bands      []Band
}

// Table is immutable after validation. Its zero value has no entries.
type Table struct {
	rows      Rows
	rehearsal bool
}

// NewTable accepts reviewed evidence only.
func NewTable(rows Rows) (*Table, error) { return build(rows, false) }

// NewRehearsalTable also accepts synthetic evidence and marks every result.
func NewRehearsalTable(rows Rows) (*Table, error) { return build(rows, true) }

func build(rows Rows, rehearsal bool) (*Table, error) {
	t := &Table{rehearsal: rehearsal, rows: Rows{
		Rates: slices.Clone(rows.Rates), Reductions: slices.Clone(rows.Reductions),
		Windows: slices.Clone(rows.Windows), Bands: slices.Clone(rows.Bands),
	}}
	for i, row := range t.rows.Rates {
		if !row.valid() {
			return nil, refuse(InvalidInput, "rate")
		}
		if err := row.Evidence.check(rehearsal, "rate"); err != nil {
			return nil, err
		}
		for _, other := range t.rows.Rates[:i] {
			if row.Tax == other.Tax && row.Jurisdiction == other.Jurisdiction && row.Subject == other.Subject &&
				row.Period.overlaps(other.Period) {
				return nil, refuse(OverlappingValidity, "rate")
			}
		}
	}
	for i, row := range t.rows.Reductions {
		if !row.Period.valid() || !label(row.Subject, 40) || !row.CBS.valid() || !row.IBS.valid() {
			return nil, refuse(InvalidInput, "reduction")
		}
		if err := row.Evidence.check(rehearsal, "reduction"); err != nil {
			return nil, err
		}
		for _, other := range t.rows.Reductions[:i] {
			if row.Subject == other.Subject && row.Period.overlaps(other.Period) {
				return nil, refuse(OverlappingValidity, "reduction")
			}
		}
	}
	for i := range t.rows.Windows {
		row := &t.rows.Windows[i]
		row.Components = slices.Clone(row.Components)
		if !row.valid() {
			return nil, refuse(InvalidInput, "window")
		}
		if err := row.Evidence.check(rehearsal, "window"); err != nil {
			return nil, err
		}
		for _, other := range t.rows.Windows[:i] {
			if row.Period.overlaps(other.Period) {
				return nil, refuse(OverlappingValidity, "window")
			}
		}
	}
	for i := range t.rows.Bands {
		row := &t.rows.Bands[i]
		row.Shares, row.Excess = slices.Clone(row.Shares), slices.Clone(row.Excess)
		if !row.valid() {
			return nil, refuse(InvalidInput, "band")
		}
		if err := row.Evidence.check(rehearsal, "band"); err != nil {
			return nil, err
		}
		for _, other := range t.rows.Bands[:i] {
			if row.Annex == other.Annex && row.Period.overlaps(other.Period) && row.Above < other.UpTo && other.Above < row.UpTo {
				return nil, refuse(OverlappingValidity, "band")
			}
		}
	}
	return t, nil
}

func (r RateRow) valid() bool {
	if !r.Period.valid() || !r.Rate.valid() || !r.UnitRate.valid() || r.Less < 0 || r.Less > r.Rate || r.Less != 0 && r.Tax != CBS ||
		r.Subject != "" && !label(r.Subject, 40) {
		return false
	}
	specific := r.Unit != ""
	if specific && (r.Tax != CBS || r.Subject == "" || !label(r.Unit, 6) || r.Rate != 0 || r.UnitRate == 0) ||
		!specific && r.UnitRate != 0 {
		return false
	}
	municipal := r.Deduction || r.Benefit || r.Withholding || r.FloorExempt
	switch r.Tax {
	case CBS:
		return r.Jurisdiction == allBrazil && !municipal && r.Transition == ""
	case IBSState:
		return digits(r.Jurisdiction, 2) && !municipal && r.Transition == ""
	case IBSCity:
		return digits(r.Jurisdiction, 7) && !municipal && r.Transition == ""
	case ICMS:
		return digits(r.Jurisdiction, 2) && !municipal && r.Transition.valid()
	case ISS:
		return digits(r.Jurisdiction, 7) && r.Subject != "" && r.Transition.valid() &&
			r.Rate <= 5*OnePercent && (r.FloorExempt || r.Rate >= r.floor())
	}
	return false
}

// floor is 2% of LC 116/2003 art. 8-A. An adjusted rate already contains the
// step of its year, so its floor contains it too. Up to 2030, the last year
// that is calculated, the steps only go down, so the first day of the row has
// the highest floor (B-BR-FIS-157).
func (r RateRow) floor() Rate {
	if r.Transition == Adjusted {
		return 2 * OnePercent / 10 * Rate(tenths(r.Period.From))
	}
	return 2 * OnePercent
}

// tenths is the part of an old tax in force in the year (EC 132/2023, ADCT
// art. 128, B-BR-FIS-155).
func tenths(date Date) int64 {
	switch date[:4] {
	case "2029":
		return 9
	case "2030":
		return 8
	}
	return 10
}

func (t Transition) valid() bool { return t == Statutory || t == Adjusted }

func (w Window) valid() bool {
	if !w.Period.valid() || len(w.Components) == 0 ||
		w.Collection != Conditional && w.Collection != DisplayOnly && w.Collection != Collectible {
		return false
	}
	for i, component := range w.Components {
		if component != CBS && component != IBSState && component != IBSCity || slices.Contains(w.Components[:i], component) {
			return false
		}
	}
	return true
}

func (b Band) valid() bool {
	if !label(b.Annex, 10) || !b.Period.valid() || !b.Above.valid() || !b.UpTo.valid() || b.Above >= b.UpTo ||
		b.Rate <= 0 || b.Rate > Whole || !b.Deduct.valid() || !whole(b.Shares) {
		return false
	}
	if len(b.Excess) == 0 {
		return true
	}
	if !whole(b.Excess) || slices.ContainsFunc(b.Excess, func(s Share) bool { return s.Tax == ISS }) {
		return false
	}
	// Every other tax appears in both lists, in any order.
	for _, share := range b.Shares {
		if share.Tax != ISS && !slices.ContainsFunc(b.Excess, func(s Share) bool { return s.Tax == share.Tax }) {
			return false
		}
	}
	return len(b.Excess) == len(b.Shares)-1
}

func whole(shares []Share) bool {
	var total Rate
	for i, share := range shares {
		switch share.Tax {
		case IRPJ, CSLL, COFINS, PISPasep, CPP, ICMS, ISS:
		default:
			return false
		}
		if share.Rate <= 0 || share.Rate > Whole ||
			slices.ContainsFunc(shares[:i], func(s Share) bool { return s.Tax == share.Tax }) {
			return false
		}
		total += share.Rate
	}
	return total == Whole
}

func (t *Table) rate(tax Tax, jurisdiction, subject string, date Date) (RateRow, error) {
	for _, row := range t.rows.Rates {
		if row.Tax == tax && row.Jurisdiction == jurisdiction && row.Subject == subject && row.Period.contains(date) {
			return row, nil
		}
	}
	return RateRow{}, refuse(NoRate, string(tax))
}

func (t *Table) window(date Date) (Window, error) {
	for _, row := range t.rows.Windows {
		if row.Period.contains(date) {
			return row, nil
		}
	}
	return Window{}, refuse(NoWindow, "date")
}

func (t *Table) reduction(subject string, date Date) (Reduction, error) {
	if subject == "" {
		return Reduction{}, nil
	}
	for _, row := range t.rows.Reductions {
		if row.Subject == subject && row.Period.contains(date) {
			return row, nil
		}
	}
	return Reduction{}, refuse(NoRate, "reduction")
}

// LegacyRate returns the ICMS or ISS rate in force after the transition
// factor. It never derives an IBS rate (B-BR-FIS-155).
func (t *Table) LegacyRate(tax Tax, jurisdiction, subject string, date Date) (Rate, []Step, error) {
	if err := date.check(); err != nil {
		return 0, nil, err
	}
	if tax != ICMS && tax != ISS {
		return 0, nil, refuse(InvalidInput, "tax")
	}
	row, err := t.rate(tax, jurisdiction, subject, date)
	if err != nil {
		return 0, nil, err
	}
	trace := tracer{}
	rate := trace.legacy(row, date)
	return rate, trace.steps, trace.err
}

func (t *tracer) legacy(row RateRow, date Date) Rate {
	field, basis := string(row.Tax)+".rate", row.Evidence.Act
	part := int64(10)
	if row.Transition == Statutory {
		part = tenths(date)
	}
	if part != 10 {
		basis += " with EC 132/2023, ADCT art. 128"
	}
	return t.scale(field, basis, row.Rate-row.Less, part, 10)
}
