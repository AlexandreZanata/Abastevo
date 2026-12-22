package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

type historyFacts struct {
	vehicles []HistoryVehicle
	nearby   map[int][]StoredSupply
	bounds   map[int]ReadingBounds
	locked   map[string]bool
	plates   []string
}

func (f *historyFacts) Clock(context.Context) (HistoryClock, error) {
	return HistoryClock{Today: "2026-12-22", Minute: "10:30", Window: 30}, nil
}
func (f *historyFacts) LockedMonths(context.Context) (map[string]bool, error) { return f.locked, nil }
func (f *historyFacts) Vehicles(_ context.Context, plates, _ []string) ([]HistoryVehicle, error) {
	f.plates = plates
	return f.vehicles, nil
}
func (f *historyFacts) Nearby(context.Context, []HistoryEntry) (map[int][]StoredSupply, error) {
	return f.nearby, nil
}
func (f *historyFacts) Bounds(_ context.Context, entries []HistoryEntry) (map[int]ReadingBounds, error) {
	out := map[int]ReadingBounds{}
	for _, e := range entries {
		b, ok := f.bounds[e.Line]
		if !ok {
			b.Stretch = "BEFORE"
		}
		out[e.Line] = b
	}
	return out, nil
}

func historyFixture() *historyFacts {
	truck := HistoryVehicle{ID: "truck", Plate: "ABC1D23", Number: "F01", Kind: "VEHICLE", State: "ACTIVE", Meter: meter.Odometer,
		Limits: map[fuel.ProductCode]int64{fuel.DieselS10: 315_000}}
	return &historyFacts{vehicles: []HistoryVehicle{
		truck,
		{ID: "machine", Number: "M01", Kind: "MACHINE", State: "INACTIVE", Meter: meter.HourMeter},
		{ID: "draft", Number: "D01", Kind: "VEHICLE", State: "DRAFT", Meter: meter.Odometer},
		{ID: "plough", Number: "P01", Kind: "IMPLEMENT", State: "ACTIVE", Meter: meter.HourMeter},
		{ID: "old", Plate: "OLD1D23", Number: "F07", Kind: "VEHICLE", State: "ARCHIVED", Meter: meter.Odometer, Disposed: "2026-06-30"},
		{ID: "new", Plate: "NEW1D23", Number: "F07", Kind: "VEHICLE", State: "ACTIVE", Meter: meter.Odometer, Acquired: "2026-06-30"},
	}}
}

func historyRow(line int, edit func(*HistoryLine)) HistoryLine {
	l := HistoryLine{Line: line, Vehicle: "F-01", Day: "2026-11-10", Product: "DIESEL_S10", Quantity: "100000", Paid: fmt.Sprint(60_000 + line), Fill: "FULL"}
	if edit != nil {
		edit(&l)
	}
	return l
}

func historySheet(lines ...HistoryLine) HistorySheet {
	return HistorySheet{Source: "FILE", Digest: strings.Repeat("a", 64), Lines: lines}
}

func codesOf(v HistoryVerdict) string {
	var out []string
	for _, p := range v.Problems {
		text := fmt.Sprintf("%d:%s", p.Line, p.Code)
		if p.Other != 0 {
			text += fmt.Sprintf("(%d)", p.Other)
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func judge(t *testing.T, facts *historyFacts, sheet HistorySheet) HistoryVerdict {
	t.Helper()
	verdict, err := JudgeHistory(t.Context(), facts, sheet)
	if err != nil {
		t.Fatal(err)
	}
	return verdict
}

// TestHistoryLineProblems pins every refusal of B-BR-EMP-832 and 833.
func TestHistoryLineProblems(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*HistoryLine)
		want string
	}{
		"accepted":                 {nil, ""},
		"plate in any writing":     {func(l *HistoryLine) { l.Vehicle = "abc-1d23" }, ""},
		"unknown":                  {func(l *HistoryLine) { l.Vehicle = "ZZZ9Z99" }, "1:VEHICLE_UNKNOWN"},
		"accents name no vehicle":  {func(l *HistoryLine) { l.Vehicle = "caminhão" }, "1:VEHICLE_UNKNOWN"},
		"draft":                    {func(l *HistoryLine) { l.Vehicle = "D01" }, "1:VEHICLE_DRAFT"},
		"implement":                {func(l *HistoryLine) { l.Vehicle = "P01" }, "1:VEHICLE_IMPLEMENT"},
		"archived inside its life": {func(l *HistoryLine) { l.Vehicle, l.Day = "OLD1D23", "2026-06-30" }, ""},
		"archived after its life":  {func(l *HistoryLine) { l.Vehicle, l.Day = "OLD1D23", "2026-07-01" }, "1:VEHICLE_NOT_IN_COMPANY"},
		"before the acquisition":   {func(l *HistoryLine) { l.Vehicle, l.Day = "NEW1D23", "2026-06-29" }, "1:VEHICLE_NOT_IN_COMPANY"},
		"both had the number":      {func(l *HistoryLine) { l.Vehicle, l.Day = "F07", "2026-06-30" }, "1:VEHICLE_AMBIGUOUS"},
		"the number changed hands": {func(l *HistoryLine) { l.Vehicle, l.Day = "F07", "2026-07-01" }, ""},
		"tomorrow":                 {func(l *HistoryLine) { l.Day = "2026-12-23" }, "1:IN_THE_FUTURE"},
		"later today":              {func(l *HistoryLine) { l.Day, l.Clock = "2026-12-22", "10:31" }, "1:IN_THE_FUTURE"},
		"today":                    {func(l *HistoryLine) { l.Day = "2026-12-22" }, ""},
		"last century":             {func(l *HistoryLine) { l.Day = "1999-12-31" }, "1:TOO_OLD"},
		"closed month":             {func(l *HistoryLine) { l.Day = "2026-10-31" }, "1:PERIOD_LOCKED"},
		"unknown fuel":             {func(l *HistoryLine) { l.Product = "KEROSENE" }, "1:PRODUCT_UNKNOWN"},
		"not sold in litres":       {func(l *HistoryLine) { l.Product = "CNG" }, "1:PRODUCT_UNKNOWN"},
		"tank does not take it":    {func(l *HistoryLine) { l.Product = "ETHANOL" }, "1:PRODUCT_NOT_ACCEPTED"},
		"no registered tank":       {func(l *HistoryLine) { l.Vehicle, l.Product, l.Quantity = "M01", "ETHANOL", "900000" }, ""},
		"no litres":                {func(l *HistoryLine) { l.Quantity = "0" }, "1:QUANTITY_INVALID"},
		"impossible litres":        {func(l *HistoryLine) { l.Quantity = "1000000001" }, "1:QUANTITY_INVALID"},
		"exactly the tanks":        {func(l *HistoryLine) { l.Quantity = "315000" }, ""},
		"more than the tanks":      {func(l *HistoryLine) { l.Quantity = "315001" }, "1:OVER_CAPACITY"},
		"no money":                 {func(l *HistoryLine) { l.Paid = "0" }, "1:PAID_INVALID"},
		"impossible money":         {func(l *HistoryLine) { l.Paid = "1000000000001" }, "1:PAID_INVALID"},
		"hours for a truck":        {func(l *HistoryLine) { l.Reading = "1250:30" }, "1:READING_INVALID"},
		"CPF in the note":          {func(l *HistoryLine) { l.Note = "motorista 000.000.001-91" }, "1:PERSONAL_NUMBER"},
		"CPF of the supplier":      {func(l *HistoryLine) { l.Supplier = "Posto Sintético 00000000191" }, "1:PERSONAL_NUMBER"},
		"CNPJ of the supplier":     {func(l *HistoryLine) { l.Supplier = "Posto Sintético 00.000.000/0001-91" }, ""},
		"everything that is wrong": {func(l *HistoryLine) { l.Vehicle, l.Quantity, l.Paid = "X", "0", "0" }, "1:VEHICLE_UNKNOWN 1:QUANTITY_INVALID 1:PAID_INVALID"},
	} {
		facts := historyFixture()
		facts.locked = map[string]bool{"2026-10": true}
		got := judge(t, facts, historySheet(historyRow(1, c.edit)))
		if codesOf(got) != c.want || (len(got.Entries) == 1) != (c.want == "") {
			t.Errorf("%s: %q with %d entries", name, codesOf(got), len(got.Entries))
		}
	}
}

func TestHistoryKeepsWhatTheSheetSays(t *testing.T) {
	got := judge(t, historyFixture(), historySheet(historyRow(7, func(l *HistoryLine) {
		l.Vehicle, l.Clock, l.Reading, l.Supplier, l.Note, l.Paid = "M01", "08:15", "1250:30", " Posto da serra ", "", "61234"
	})))
	e := got.Entries[0]
	if e.AssetID != "machine" || e.Meter != meter.HourMeter || *e.Reading != 4_501_800 || e.Paid != 61_234 || e.At.Clock() != "08:15" || e.Supplier != "Posto da serra" || e.Doubt {
		t.Fatalf("%+v", e)
	}
	if p := got.Preview(); p.Accepted != 1 || p.Refused != 0 || p.Paid != "61234" || p.Quantity != "100000" || p.Problems == nil {
		t.Fatalf("%+v", p)
	}
}

func TestHistoryPilotNeverSearchesPlates(t *testing.T) {
	facts, sheet := historyFixture(), historySheet(historyRow(1, func(l *HistoryLine) { l.Vehicle = "ABC1D23" }))
	sheet.Pilot = true
	if got := judge(t, facts, sheet); codesOf(got) != "1:VEHICLE_UNKNOWN" || len(facts.plates) != 0 {
		t.Fatalf("%q %v", codesOf(got), facts.plates)
	}
}

func TestHistoryNeverRepeatsAFueling(t *testing.T) {
	facts := historyFixture()
	supply := func(code HistoryCode, clock string, quantity, paid int64) StoredSupply {
		at, err := fuel.NewMoment("2026-11-10", clock)
		if err != nil {
			t.Fatal(err)
		}
		return StoredSupply{Code: code, Supply: fuel.Supply{AssetID: "truck", Product: fuel.DieselS10, At: at, Quantity: quantity, Paid: paid}}
	}
	facts.nearby = map[int][]StoredSupply{
		2: {supply(HistoryAlreadyRecorded, "14:00", 99_999, 60_002)},
		3: {supply(HistoryAlreadyImported, "", 100_000, 1)},
		4: {supply(HistoryAlreadyDispensed, "08:00", 100_000, 60_004)},
		// A driver recorded the same total six hours later: another fueling.
		5: {supply(HistoryAlreadyRecorded, "14:00", 1, 60_005)},
	}
	at := func(clock string) func(*HistoryLine) { return func(l *HistoryLine) { l.Clock = clock } }
	got := judge(t, facts, historySheet(historyRow(2, nil), historyRow(3, nil), historyRow(4, at("20:00")), historyRow(5, at("08:00")),
		historyRow(6, func(l *HistoryLine) { l.Day = "2026-11-12" }), historyRow(9, func(l *HistoryLine) { l.Day = "2026-11-12" }),
		historyRow(10, func(l *HistoryLine) { l.Day, l.Quantity = "2026-11-12", "100001" })))
	if want := "2:ALREADY_RECORDED 3:ALREADY_IMPORTED 4:ALREADY_DISPENSED 9:REPEATED_LINE(6)"; codesOf(got) != want || len(got.Entries) != 3 {
		t.Fatalf("%q with %d entries", codesOf(got), len(got.Entries))
	}
}

func TestHistoryReadingInDoubtKeepsTheLine(t *testing.T) {
	facts := historyFixture()
	limit := func(n int64) *int64 { return &n }
	opening := ReadingBounds{Stretch: "BEFORE", Above: limit(19_000_000)}
	facts.bounds = map[int]ReadingBounds{1: opening, 2: opening, 3: opening, 4: opening, 5: {Stretch: "s1", Below: limit(20_000_000)}, 6: {}}
	reading := func(line, day int, text string) HistoryLine {
		return historyRow(line, func(l *HistoryLine) { l.Day, l.Reading = fmt.Sprintf("2026-11-%02d", day), text })
	}
	got := judge(t, facts, historySheet(reading(1, 1, "18000"), reading(2, 2, "91000"), reading(3, 3, "18500"), reading(4, 4, "19000.001"),
		reading(5, 5, "19999.999"), reading(6, 6, "20500"), historyRow(7, func(l *HistoryLine) { l.Day = "2026-11-07" })))
	if want := "2:READING_IN_DOUBT 4:READING_IN_DOUBT 5:READING_IN_DOUBT 6:READING_IN_DOUBT"; codesOf(got) != want || len(got.Entries) != 7 {
		t.Fatalf("%q with %d entries", codesOf(got), len(got.Entries))
	}
	if e := got.Entries[1]; !e.Doubt || *e.Reading != 91_000_000 {
		t.Fatalf("the declared reading was changed: %+v", e)
	}
	if p := got.Preview(); p.Doubts != 4 || p.Refused != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestHistoryProofFollowsEveryOutcome(t *testing.T) {
	sheet := historySheet(historyRow(1, nil), historyRow(2, func(l *HistoryLine) { l.Day = "2026-11-11" }))
	first := judge(t, historyFixture(), sheet).Proof(sheet.PayloadDigest())
	if again := judge(t, historyFixture(), sheet).Proof(sheet.PayloadDigest()); again != first {
		t.Fatal("the same decision has two proofs")
	}
	moved := historyFixture()
	moved.vehicles[0].ID = "another"
	closed := historyFixture()
	closed.locked = map[string]bool{"2026-11": true}
	for name, facts := range map[string]*historyFacts{"another vehicle": moved, "a closed month": closed} {
		if judge(t, facts, sheet).Proof(sheet.PayloadDigest()) == first {
			t.Errorf("%s kept the proof", name)
		}
	}
	other := historySheet(slices.Clone(sheet.Lines)...)
	other.Lines[1].Paid = "1"
	if other.PayloadDigest() == sheet.PayloadDigest() {
		t.Error("another amount is the same request")
	}
}

func TestHistorySheetRefusesWhatThePanelNeverSends(t *testing.T) {
	many := make([]HistoryLine, MaxHistoryLines+1)
	for i := range many {
		many[i] = historyRow(i+1, nil)
	}
	if err := historySheet(many[:MaxHistoryLines]...).Validate(); err != nil {
		t.Fatal(err)
	}
	line := func(edit func(*HistoryLine)) HistorySheet { return historySheet(historyRow(1, edit)) }
	source := line(nil)
	source.Source = "APP"
	digest := line(nil)
	digest.Digest = strings.Repeat("A", 64)
	for name, sheet := range map[string]HistorySheet{
		"too many": historySheet(many...), "none": historySheet(), "another source": source, "no digest": digest,
		"twice the same line": historySheet(historyRow(1, nil), historyRow(1, nil)),
		"a float":             line(func(l *HistoryLine) { l.Quantity = "1.5" }),
		"negative money":      line(func(l *HistoryLine) { l.Paid = "-1" }),
		"no such day":         line(func(l *HistoryLine) { l.Day = "2026-02-30" }),
		"no such fill":        line(func(l *HistoryLine) { l.Fill = "" }),
		"a control character": line(func(l *HistoryLine) { l.Note = "a\nb" }),
		"a long note":         line(func(l *HistoryLine) { l.Note = strings.Repeat("é", 281) }),
		"no vehicle":          line(func(l *HistoryLine) { l.Vehicle = " " }),
	} {
		if _, err := JudgeHistory(t.Context(), historyFixture(), sheet); !errors.Is(err, review.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHistoryPolicyIsTheImportRight(t *testing.T) {
	for write, want := range map[bool]access.Policy{
		true:  {Permission: "import.batch.run", Capability: "organizations", Effect: access.OperationalWrite, Fresh: true},
		false: {Permission: "import.batch.run", Capability: "organizations", Effect: access.Read},
	} {
		if got := HistoryPolicy(write); got != want || got.Validate() != nil {
			t.Fatalf("%+v", got)
		}
	}
}
