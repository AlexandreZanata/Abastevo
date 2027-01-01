package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp8History.lean. Day 1 is 2000-01-01 and a clock is a minute of the day.
func emp8Day(n int64) string {
	return time.Date(2000, 1, int(n), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

func emp8Clock(n *int64) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", *n/60, *n%60)
}

// emp8Key writes an even key as a plate and an odd one as a fleet number.
func emp8Key(n int64) (plate, number string) {
	if n%2 == 0 {
		return fmt.Sprintf("ABC1D%02d", n), ""
	}
	return "", fmt.Sprintf("K%02d", n)
}

type emp8Supply struct {
	Asset, Day, Quantity, Paid int64
	Product                    fuel.ProductCode
	Clock                      *int64
}

type emp8Sheet struct {
	Day, Clock, Window int64
	Vehicles           []struct {
		ID, Key            int64
		Draft, Implement   bool
		Acquired, Disposed *int64
		Limits             [][2]json.RawMessage
	}
	Lines []struct {
		Line                         int
		Vehicle, Day, Quantity, Paid int64
		Clock                        *int64
		Product, Reading             string
		Personal, Closed             bool
	}
	Stored [][3]json.RawMessage
	Bounds []struct {
		Line, Stretch int
		Below, Above  *int64
	}
}

func emp8Read(t *testing.T, raw json.RawMessage, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

type emp8Facts struct {
	historyFacts
	clock HistoryClock
}

func (f *emp8Facts) Clock(context.Context) (HistoryClock, error) { return f.clock, nil }

func (s emp8Sheet) build(t *testing.T) (*emp8Facts, HistorySheet) {
	facts := &emp8Facts{clock: HistoryClock{Today: emp8Day(s.Day), Minute: emp8Clock(&s.Clock), Window: s.Window}}
	facts.nearby, facts.bounds, facts.locked = map[int][]StoredSupply{}, map[int]ReadingBounds{}, map[string]bool{}
	for _, v := range s.Vehicles {
		// The state says nothing about the days: an archived vehicle has a life like the others.
		vehicle := HistoryVehicle{ID: fmt.Sprint(v.ID), Kind: "VEHICLE", State: "ARCHIVED", Meter: meter.Odometer}
		vehicle.Plate, vehicle.Number = emp8Key(v.Key)
		if v.Draft {
			vehicle.State = "DRAFT"
		}
		if v.Implement {
			vehicle.Kind = "IMPLEMENT"
		}
		if v.Acquired != nil {
			vehicle.Acquired = emp8Day(*v.Acquired)
		}
		if v.Disposed != nil {
			vehicle.Disposed = emp8Day(*v.Disposed)
		}
		for _, limit := range v.Limits {
			var product fuel.ProductCode
			var most int64
			emp8Read(t, limit[0], &product)
			emp8Read(t, limit[1], &most)
			if vehicle.Limits == nil {
				vehicle.Limits = map[fuel.ProductCode]int64{}
			}
			vehicle.Limits[product] = most
		}
		facts.vehicles = append(facts.vehicles, vehicle)
	}
	var lines []HistoryLine
	for _, l := range s.Lines {
		plate, number := emp8Key(l.Vehicle)
		line := HistoryLine{Line: l.Line, Vehicle: plate + number, Day: emp8Day(l.Day), Clock: emp8Clock(l.Clock),
			Product: l.Product, Quantity: strconv.FormatInt(l.Quantity, 10), Paid: strconv.FormatInt(l.Paid, 10),
			Fill: "FULL", Reading: l.Reading}
		if l.Personal {
			line.Note = "motorista 000.000.001-91"
		}
		if l.Closed {
			facts.locked[line.Day[:7]] = true
		}
		lines = append(lines, line)
	}
	for _, near := range s.Stored {
		var line int
		var supply emp8Supply
		var code HistoryCode
		for n, target := range []any{&line, &supply, &code} {
			emp8Read(t, near[n], target)
		}
		at, err := fuel.NewMoment(emp8Day(supply.Day), emp8Clock(supply.Clock))
		if err != nil {
			t.Fatal(err)
		}
		facts.nearby[line] = append(facts.nearby[line], StoredSupply{Code: code,
			Supply: fuel.Supply{AssetID: fmt.Sprint(supply.Asset), Product: supply.Product, At: at,
				Quantity: supply.Quantity, Paid: supply.Paid}})
	}
	for _, b := range s.Bounds {
		bounds := ReadingBounds{Below: b.Below, Above: b.Above}
		if b.Stretch != 0 {
			bounds.Stretch = fmt.Sprint(b.Stretch)
		}
		facts.bounds[b.Line] = bounds
	}
	for _, l := range s.Lines {
		if _, ok := facts.bounds[l.Line]; !ok {
			facts.bounds[l.Line] = ReadingBounds{Stretch: "1"}
		}
	}
	return facts, HistorySheet{Source: "PASTED", Digest: strings.Repeat("b", 64), Lines: lines}
}

func TestLeanEmp8HistorySheet(t *testing.T) {
	type problem struct {
		Line  int
		Code  HistoryCode
		Other int
	}
	type entry struct {
		Line  int
		Asset int64
		Doubt bool
	}
	type out struct {
		Problems []problem
		Entries  []entry
	}
	leancontract.Replay(t, "emp8/history-sheet", func(c emp8Sheet) out {
		facts, sheet := c.build(t)
		verdict, err := JudgeHistory(t.Context(), facts, sheet)
		if err != nil {
			t.Fatal(err)
		}
		got := out{Problems: []problem{}, Entries: []entry{}}
		for _, p := range verdict.Problems {
			got.Problems = append(got.Problems, problem(p))
		}
		for _, e := range verdict.Entries {
			asset, err := strconv.ParseInt(e.AssetID, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			got.Entries = append(got.Entries, entry{e.Line, asset, e.Doubt})
		}
		return got
	})
}

// A preview is what the member read: another refusal, or another request with the same outcome, is another proof
// (B-BR-EMP-836). Not in the model: the proof is a digest.
func TestEmp8HistoryProofCoversTheRefusalsAndTheRequest(t *testing.T) {
	seen := HistoryVerdict{Entries: []HistoryEntry{{Line: 1, AssetID: "a"}},
		Problems: []HistoryProblem{{Line: 2, Code: HistoryRepeatedLine}}}
	first := seen.Proof("request")
	if seen.Proof("another request") == first {
		t.Error("another request kept the proof")
	}
	for name, problems := range map[string][]HistoryProblem{
		"no refusal":            {},
		"another line":          {{Line: 3, Code: HistoryRepeatedLine}},
		"another reason":        {{Line: 2, Code: HistoryReadingInDoubt}},
		"another line repeated": {{Line: 2, Code: HistoryRepeatedLine, Other: 1}},
	} {
		if (HistoryVerdict{Entries: seen.Entries, Problems: problems}).Proof("request") == first {
			t.Errorf("%s kept the proof", name)
		}
	}
}

// One batch has at most 500 lines (B-BR-EMP-831).
func TestEmp8HistoryBatchHasAtMost500Lines(t *testing.T) {
	lines := make([]HistoryLine, 501)
	for i := range lines {
		lines[i] = HistoryLine{Line: i + 1, Vehicle: "K01", Day: emp8Day(1), Product: "DIESEL_S10", Quantity: "1",
			Paid: "1", Fill: "FULL"}
	}
	sheet := HistorySheet{Source: "PASTED", Digest: strings.Repeat("b", 64), Lines: lines[:500]}
	if err := sheet.Validate(); err != nil {
		t.Error(err)
	}
	if sheet.Lines = lines; sheet.Validate() == nil {
		t.Error("501 lines were accepted")
	}
}
