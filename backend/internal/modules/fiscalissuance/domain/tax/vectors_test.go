package tax

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const vectorDirectory = "../../../../../../contracts/testdata/enterprise/fiscal"

type wireEvidence struct {
	Act        string `json:"act"`
	Source     string `json:"source"`
	Reviewer   string `json:"reviewer"`
	ReviewedOn Date   `json:"reviewed_on"`
	Synthetic  bool   `json:"synthetic"`
}

type wireRate struct {
	Tax          Tax          `json:"tax"`
	Jurisdiction string       `json:"jurisdiction"`
	Subject      string       `json:"subject"`
	From         Date         `json:"from"`
	Until        Date         `json:"until"`
	Rate         string       `json:"rate"`
	Less         string       `json:"less"`
	Unit         string       `json:"unit"`
	UnitRate     string       `json:"unit_rate"`
	Transition   Transition   `json:"transition"`
	Deduction    bool         `json:"deduction"`
	Benefit      bool         `json:"benefit"`
	Withholding  bool         `json:"withholding"`
	FloorExempt  bool         `json:"floor_exempt"`
	Evidence     wireEvidence `json:"evidence"`
}

type wireRows struct {
	Rates      []wireRate `json:"rates"`
	Reductions []struct {
		Subject  string       `json:"subject"`
		From     Date         `json:"from"`
		Until    Date         `json:"until"`
		CBS      string       `json:"cbs"`
		IBS      string       `json:"ibs"`
		Evidence wireEvidence `json:"evidence"`
	} `json:"reductions"`
	Windows []struct {
		From          Date         `json:"from"`
		Until         Date         `json:"until"`
		Components    []Tax        `json:"components"`
		Collection    Collection   `json:"collection"`
		InTotal       bool         `json:"in_total"`
		Contributions bool         `json:"contributions"`
		Evidence      wireEvidence `json:"evidence"`
	} `json:"windows"`
	Bands []struct {
		Annex    string       `json:"annex"`
		From     Date         `json:"from"`
		Until    Date         `json:"until"`
		Above    Money        `json:"above"`
		UpTo     Money        `json:"up_to"`
		Rate     string       `json:"rate"`
		Deduct   Money        `json:"deduct"`
		Shares   [][2]string  `json:"shares"`
		Excess   [][2]string  `json:"excess"`
		Evidence wireEvidence `json:"evidence"`
	} `json:"bands"`
}

type wireOperation struct {
	Date     Date     `json:"date"`
	State    string   `json:"state"`
	City     string   `json:"city"`
	Regime   Regime   `json:"regime"`
	Duties   Duties   `json:"duties"`
	Rounding Rounding `json:"rounding"`
	Lines    []struct {
		Treatment  Treatment `json:"treatment"`
		Subject    string    `json:"subject"`
		Price      Money     `json:"price"`
		Additions  Money     `json:"additions"`
		Discount   Money     `json:"discount"`
		Adjustment Money     `json:"adjustment"`
		ICMS       Money     `json:"icms"`
		ISS        Money     `json:"iss"`
		PIS        Money     `json:"pis"`
		COFINS     Money     `json:"cofins"`
		Quantity   string    `json:"quantity"`
		Unit       string    `json:"unit"`
	} `json:"lines"`
}

type wireAdjustment struct {
	Amount  Money  `json:"amount"`
	Percent string `json:"percent"`
}

type wireCase struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Input    json.RawMessage `json:"input"`
	Expected json.RawMessage `json:"expected"`
	Refusal  []string        `json:"refusal"`
}

func strict(t *testing.T, raw []byte, target any) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		t.Fatal(err)
	}
}

func rate(t *testing.T, text string) Rate {
	t.Helper()
	if text == "" {
		return 0
	}
	value, err := ParseRate(text)
	if err != nil {
		t.Fatal(text, err)
	}
	return value
}

func shares(t *testing.T, wire [][2]string) []Share {
	var list []Share
	for _, pair := range wire {
		list = append(list, Share{Tax(pair[0]), rate(t, pair[1])})
	}
	return list
}

func (w wireRows) rows(t *testing.T) Rows {
	t.Helper()
	var rows Rows
	for _, r := range w.Rates {
		var unit UnitRate
		if r.UnitRate != "" {
			var err error
			if unit, err = ParseUnitRate(r.UnitRate); err != nil {
				t.Fatal(err)
			}
		}
		rows.Rates = append(rows.Rates, RateRow{Tax: r.Tax, Jurisdiction: r.Jurisdiction, Subject: r.Subject,
			Period: Period{r.From, r.Until}, Rate: rate(t, r.Rate), Less: rate(t, r.Less), Unit: r.Unit, UnitRate: unit,
			Transition: r.Transition, Deduction: r.Deduction, Benefit: r.Benefit, Withholding: r.Withholding,
			FloorExempt: r.FloorExempt, Evidence: Evidence(r.Evidence)})
	}
	for _, r := range w.Reductions {
		rows.Reductions = append(rows.Reductions, Reduction{r.Subject, Period{r.From, r.Until}, rate(t, r.CBS), rate(t, r.IBS), Evidence(r.Evidence)})
	}
	for _, r := range w.Windows {
		rows.Windows = append(rows.Windows, Window{Period{r.From, r.Until}, r.Components, r.Collection, r.InTotal, r.Contributions, Evidence(r.Evidence)})
	}
	for _, r := range w.Bands {
		rows.Bands = append(rows.Bands, Band{r.Annex, Period{r.From, r.Until}, r.Above, r.UpTo, rate(t, r.Rate), r.Deduct,
			shares(t, r.Shares), shares(t, r.Excess), Evidence(r.Evidence)})
	}
	return rows
}

func (w wireOperation) operation(t *testing.T) Operation {
	op := Operation{Date: w.Date, State: w.State, City: w.City, Regime: w.Regime, Duties: w.Duties, Rounding: w.Rounding}
	for _, l := range w.Lines {
		var quantity Quantity
		if l.Quantity != "" {
			var err error
			if quantity, err = ParseQuantity(l.Quantity); err != nil {
				t.Fatal(err)
			}
		}
		op.Lines = append(op.Lines, Line{l.Treatment, l.Subject, l.Price, l.Additions, l.Discount, l.Adjustment, l.ICMS, l.ISS, l.PIS, l.COFINS, quantity, l.Unit})
	}
	return op
}

// plain renders a rate as the shortest decimal, as in the vector files.
func plain(value Rate) string {
	text := strconv.FormatInt(int64(value), 10)
	text = strings.Repeat("0", max(0, 7-len(text))) + text
	return strings.TrimRight(strings.TrimRight(text[:len(text)-6]+"."+text[len(text)-6:], "0"), ".")
}

func totals(list []Total) []any {
	out := []any{}
	for _, total := range list {
		out = append(out, []any{total.Tax, total.Displayed, total.Collectible})
	}
	return out
}

func replay(t *testing.T, steps []Step) {
	t.Helper()
	if len(steps) == 0 {
		t.Fatal("empty trace")
	}
	for _, step := range steps {
		got, err := step.Replay()
		if err != nil || got != step.Result || step.Basis == "" || step.Field == "" {
			t.Fatalf("step %+v replayed as %d, %v", step, got, err)
		}
	}
}

func execute(t *testing.T, table *Table, c wireCase) (any, error) {
	t.Helper()
	switch c.Kind {
	case "operation":
		var in wireOperation
		strict(t, c.Input, &in)
		r, err := table.Calculate(in.operation(t))
		if err != nil {
			return r, err
		}
		replay(t, r.Trace)
		lines := []any{}
		for _, line := range r.Lines {
			components := []any{}
			for _, x := range line.Components {
				effective := plain(x.Effective)
				if x.Unit != "" {
					effective = ""
				}
				components = append(components, []any{x.Tax, effective, x.Displayed, x.Collectible})
			}
			lines = append(lines, map[string]any{"net": line.Net, "base": line.Base, "components": components})
		}
		return map[string]any{"collection": r.Collection, "lines": lines, "totals": totals(r.Totals), "net": r.Net,
			"document_total": r.DocumentTotal, "charged_total": r.ChargedTotal}, nil
	case "service":
		var in struct {
			Date        Date           `json:"date"`
			Regime      Regime         `json:"regime"`
			Incidence   string         `json:"incidence"`
			Code        string         `json:"code"`
			Price       Money          `json:"price"`
			Discount    Money          `json:"unconditional_discount"`
			Conditional Money          `json:"conditional_discount"`
			Deduction   wireAdjustment `json:"deduction"`
			Benefit     wireAdjustment `json:"benefit"`
			Party       Party          `json:"iss_party"`
			PIS         Money          `json:"pis"`
			COFINS      Money          `json:"cofins"`
			Withheld    struct {
				CP     Money `json:"cp"`
				IRRF   Money `json:"irrf"`
				CSLL   Money `json:"csll"`
				PIS    Money `json:"pis"`
				COFINS Money `json:"cofins"`
			} `json:"withheld"`
			State      string   `json:"state"`
			City       string   `json:"city"`
			Subject    string   `json:"subject"`
			Adjustment Money    `json:"base_adjustment"`
			Duties     Duties   `json:"duties"`
			Rounding   Rounding `json:"rounding"`
		}
		strict(t, c.Input, &in)
		r, err := table.CalculateService(Service{Date: in.Date, Regime: in.Regime, Incidence: in.Incidence, Code: in.Code, Price: in.Price,
			UnconditionalDiscount: in.Discount, ConditionalDiscount: in.Conditional,
			Deduction: Adjustment{in.Deduction.Amount, rate(t, in.Deduction.Percent)},
			Benefit:   Adjustment{in.Benefit.Amount, rate(t, in.Benefit.Percent)}, ISSParty: in.Party, PIS: in.PIS, COFINS: in.COFINS,
			Withheld: Withheld(in.Withheld), State: in.State, City: in.City, Subject: in.Subject, BaseAdjustment: in.Adjustment,
			Duties: in.Duties, Rounding: in.Rounding})
		if err != nil {
			return r, err
		}
		replay(t, r.Trace)
		replay(t, r.RTC.Trace)
		return map[string]any{"deduction": r.Deduction, "benefit": r.Benefit, "base": r.Base, "rate": plain(r.Rate), "iss": r.ISS,
			"withheld": r.WithheldTotal, "net": r.Net, "totals": totals(r.RTC.Totals), "document_total": r.DocumentTotal,
			"charged_total": r.ChargedTotal}, nil
	case "legacy":
		var in struct {
			Date         Date   `json:"date"`
			Tax          Tax    `json:"tax"`
			Jurisdiction string `json:"jurisdiction"`
			Subject      string `json:"subject"`
		}
		strict(t, c.Input, &in)
		value, steps, err := table.LegacyRate(in.Tax, in.Jurisdiction, in.Subject, in.Date)
		if err != nil {
			return value, err
		}
		replay(t, steps)
		return map[string]any{"rate": plain(value)}, nil
	case "simples":
		var in struct {
			Date     Date     `json:"date"`
			Annex    string   `json:"annex"`
			Trailing Money    `json:"trailing"`
			Revenue  Money    `json:"revenue"`
			Rounding Rounding `json:"rounding"`
		}
		strict(t, c.Input, &in)
		r, err := table.CalculateSimples(SimplesFacts(in))
		if err != nil {
			return r, err
		}
		replay(t, r.Trace)
		amounts, sum := []any{}, Money(0)
		for _, share := range r.Shares {
			amounts = append(amounts, []any{share.Tax, share.Amount})
			sum += share.Amount
		}
		if sum != r.Total {
			t.Fatalf("shares %d, total %d", sum, r.Total)
		}
		return map[string]any{"nominal": plain(r.Nominal), "effective": plain(r.Effective), "total": r.Total,
			"iss_capped": r.ISSCapped, "shares": amounts}, nil
	case "allocate":
		var in struct {
			Discount Money   `json:"discount"`
			Values   []Money `json:"values"`
		}
		strict(t, c.Input, &in)
		got, err := Allocate(in.Discount, in.Values)
		if err != nil {
			return got, err
		}
		return map[string]any{"shares": got}, nil
	case "reconcile":
		var in struct {
			Operation wireOperation `json:"operation"`
			Declared  struct {
				Lines         [][][2]any `json:"lines"`
				Totals        [][2]any   `json:"totals"`
				DocumentTotal Money      `json:"document_total"`
			} `json:"declared"`
			Tolerance Money `json:"tolerance"`
		}
		strict(t, c.Input, &in)
		expected, err := table.Calculate(in.Operation.operation(t))
		if err != nil {
			t.Fatal(err)
		}
		amounts := func(pairs [][2]any) (list []Amount) {
			for _, pair := range pairs {
				list = append(list, Amount{Tax(pair[0].(string)), Money(pair[1].(float64))})
			}
			return list
		}
		declared := Declared{Totals: amounts(in.Declared.Totals), DocumentTotal: in.Declared.DocumentTotal}
		for _, line := range in.Declared.Lines {
			declared.Lines = append(declared.Lines, amounts(line))
		}
		got, err := Reconcile(expected, declared, in.Tolerance)
		if err != nil {
			return got, err
		}
		differences := []any{}
		for _, d := range got {
			differences = append(differences, []any{d.Path, d.Declared, d.Expected, d.Tolerated})
		}
		return map[string]any{"differences": differences}, nil
	case "table":
		var in struct {
			Mode string   `json:"mode"`
			Rows wireRows `json:"rows"`
		}
		strict(t, c.Input, &in)
		build := NewTable
		if in.Mode == "REHEARSAL" {
			build = NewRehearsalTable
		} else if in.Mode != "REVIEWED" {
			t.Fatal(in.Mode)
		}
		got, err := build(in.Rows.rows(t))
		if err != nil {
			return got, err
		}
		return map[string]any{"accepted": got != nil}, nil
	case "number":
		var in struct{ Type, Text string }
		strict(t, c.Input, &in)
		var value int64
		var err error
		switch in.Type {
		case "rate":
			var v Rate
			v, err = ParseRate(in.Text)
			value = int64(v)
		case "quantity":
			var v Quantity
			v, err = ParseQuantity(in.Text)
			value = int64(v)
		case "unit_rate":
			var v UnitRate
			v, err = ParseUnitRate(in.Text)
			value = int64(v)
		default:
			t.Fatal(in.Type)
		}
		if err != nil {
			return value, err
		}
		return map[string]any{"value": value}, nil
	}
	t.Fatalf("unknown kind %q", c.Kind)
	return nil, nil
}

func loadVectors(t *testing.T, name string) (Rows, []wireCase) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(vectorDirectory, name))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Version    int        `json:"format_version"`
		Provenance string     `json:"provenance"`
		Table      wireRows   `json:"table"`
		Cases      []wireCase `json:"cases"`
	}
	strict(t, raw, &file)
	if file.Version != 1 || file.Provenance == "" || len(file.Cases) < 100 {
		t.Fatalf("%s: version %d with %d cases", name, file.Version, len(file.Cases))
	}
	return file.Table.rows(t), file.Cases
}

func normalized(t *testing.T, value any) any {
	t.Helper()
	raw, ok := value.(json.RawMessage)
	if !ok {
		var err error
		if raw, err = json.Marshal(value); err != nil {
			t.Fatal(err)
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out any
	if err := decoder.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func rehearsal(t *testing.T) *Table {
	t.Helper()
	rows, _ := loadVectors(t, "tax-v1.json")
	table, err := NewRehearsalTable(rows)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestSharedVectors(t *testing.T) {
	table := rehearsal(t)
	seen, codes := map[string]bool{}, map[Code]bool{}
	for _, name := range []string{"tax-v1.json", "tax-differential-v1.json"} {
		_, cases := loadVectors(t, name)
		for _, c := range cases {
			t.Run(c.ID, func(t *testing.T) {
				if c.ID == "" || seen[c.ID] || (c.Expected == nil) == (c.Refusal == nil) {
					t.Fatal("malformed or repeated case")
				}
				seen[c.ID] = true
				got, err := execute(t, table, c)
				if c.Refusal != nil {
					var refusal *Refusal
					if !errors.As(err, &refusal) || len(c.Refusal) != 2 || string(refusal.Code) != c.Refusal[0] || refusal.Field != c.Refusal[1] {
						t.Fatalf("got %v, want %v", err, c.Refusal)
					}
					if value := reflect.ValueOf(got); value.IsValid() && !value.IsZero() {
						t.Fatalf("refusal returned a partial result: %+v", got)
					}
					codes[refusal.Code] = true
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if got, want := normalized(t, got), normalized(t, c.Expected); !reflect.DeepEqual(got, want) {
					t.Fatalf("got  %v\nwant %v", got, want)
				}
			})
		}
	}
	for _, code := range []Code{InvalidInput, OutOfRange, PrecisionLoss, NoRate, NoBand, OverlappingValidity, Unreviewed,
		UndecidedCollection, UnsupportedDate, UnsupportedRegime, UnsupportedTreatment, TaxedUpstream, UnitMismatch, NegativeBase,
		NegativeNet, ConflictingRule, BelowISSFloor, NotPermitted, StartOfActivity, AboveSublimit, MissingComponent} {
		if !codes[code] {
			t.Errorf("no vector refuses with %s", code)
		}
	}
}
