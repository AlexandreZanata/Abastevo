package domain

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// usualWeek is a week of the usual size with the same prices as the one before.
func usualWeek() WeekFacts {
	f := WeekFacts{Quarantined: map[string]int64{}, HasBase: true}
	states := map[string]int64{"SP": 6000, "MG": 2500, "RR": 40, "AP": 9}
	for _, fuel := range []struct {
		product string
		rows    int64
	}{{"GASOLINE_REGULAR", 5000}, {"ETHANOL", 4000}, {"LPG_P13", 3000}, {"CNG", 300}, {"DIESEL_S500", 60}} {
		f.Fuels = append(f.Fuels, FuelChange{Product: fuel.product, Rows: fuel.rows, BaseRows: fuel.rows, Median: 6000, BaseMedian: 6000, Pairs: fuel.rows * 2 / 3, PairRatio: 1})
		f.Staged += fuel.rows
	}
	f.BaseRows = f.Staged
	f.Cities = &Coverage{Rows: f.Staged, Cities: 380, States: states}
	f.BaseCities = &Coverage{Rows: f.Staged, Cities: 380, States: maps.Clone(states)}
	return f
}

// lose takes a share of the rows of a fuel away from the new week.
func (f *WeekFacts) lose(product string, share float64) {
	for i := range f.Fuels {
		if f.Fuels[i].Product == product {
			lost := int64(share * float64(f.Fuels[i].Rows))
			f.Fuels[i].Rows -= lost
			f.Staged -= lost
		}
	}
}

func (f *WeekFacts) price(product string, ratio float64) {
	for i := range f.Fuels {
		if f.Fuels[i].Product == product {
			f.Fuels[i].Median *= ratio
			f.Fuels[i].PairRatio = ratio
		}
	}
}

func TestReviewWeek(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*WeekFacts)
		want   string // codes, in the order of the findings
		detail string // of the first one
	}{
		{"the same week", func(*WeekFacts) {}, "", ""},
		{"gnv disappears", func(f *WeekFacts) { f.lose("CNG", 1) }, HoldProductGone, "CNG: 0 rows, 300 before"},
		{"gnv keeps 10 percent", func(f *WeekFacts) { f.lose("CNG", 0.9) }, "", ""},
		{"gnv keeps 9 percent", func(f *WeekFacts) { f.lose("CNG", 0.91) }, HoldProductGone, "CNG: 27 rows, 300 before"},
		{"ethanol keeps 40 percent", func(f *WeekFacts) { f.lose("ETHANOL", 0.6) }, "", ""},
		{"ethanol keeps 39 percent", func(f *WeekFacts) { f.lose("ETHANOL", 0.61) }, HoldProductGone, "ETHANOL: 1560 rows, 4000 before"},
		{"a fuel with few rows disappears", func(f *WeekFacts) { f.lose("DIESEL_S500", 1) }, "", ""},
		{"a fuel 26 percent dearer", func(f *WeekFacts) { f.price("ETHANOL", 1.26) }, HoldPriceJump, "ETHANOL: +26%"},
		{"a fuel 26 percent cheaper", func(f *WeekFacts) { f.price("ETHANOL", 0.74) }, HoldPriceJump, "ETHANOL: -26%"},
		{"a fuel 25 percent dearer", func(f *WeekFacts) { f.price("ETHANOL", 1.25) }, "", ""},
		{"a fuel 10 percent dearer", func(f *WeekFacts) { f.price("ETHANOL", 1.10) }, "", ""},
		{"no stations in common", func(f *WeekFacts) {
			f.price("ETHANOL", 1.4)
			f.Fuels[1].Pairs, f.Fuels[1].PairRatio = 0, 0
		}, HoldPriceJump, "ETHANOL: +40%"},
		{"too few rows to compare a price", func(f *WeekFacts) {
			f.price("DIESEL_S500", 1.4)
		}, "", ""},
		{"a state disappears with 15 percent of the rows", func(f *WeekFacts) {
			f.lose("GASOLINE_REGULAR", 0.2)
			f.lose("ETHANOL", 0.2)
			delete(f.Cities.States, "MG")
			delete(f.Cities.States, "RR")
			delete(f.Cities.States, "AP")
		}, HoldStatesMissing, "MG, RR"},
		{"a small state disappears", func(f *WeekFacts) { delete(f.Cities.States, "RR") }, "", ""},
		{"two small states with 1 percent of the rows", func(f *WeekFacts) {
			f.BaseCities.States["AC"] = 83
			delete(f.Cities.States, "RR")
		}, "", ""},
		{"two small states with over 1 percent of the rows", func(f *WeekFacts) {
			f.BaseCities.States["AC"] = 84
			delete(f.Cities.States, "RR")
		}, HoldStatesMissing, "AC, RR"},
		{"30 percent fewer cities", func(f *WeekFacts) { f.Cities.Cities = 266 }, "", ""},
		{"31 percent fewer cities", func(f *WeekFacts) { f.Cities.Cities = 262 }, HoldCitiesDrop, "262 cities, 380 before"},
		{"2 percent of the cities unknown", func(f *WeekFacts) { f.Cities.Rows, f.Cities.UnknownRows = 9800, 200 }, "", ""},
		{"5 percent of the cities unknown", func(f *WeekFacts) { f.Cities.Rows, f.Cities.UnknownRows = 9500, 500 }, HoldCitiesUnknown, "500 of 10000 rows"},
		{"the older week has no cities", func(f *WeekFacts) { f.BaseCities = nil }, "", ""},
		{"a fifth fewer rows", func(f *WeekFacts) { f.Staged = f.BaseRows * 7 / 10 }, HoldRowDrop, "8652 rows, 12360 before"},
		{"prices per kilogram", func(f *WeekFacts) {
			f.lose("LPG_P13", 1)
			f.Quarantined["unit-mismatch"] = 3000
		}, "unit-mismatch row-drop product-gone", "3000 of 12360 rows"},
		{"a few rows with another unit", func(f *WeekFacts) { f.Quarantined["unit-mismatch"] = 120 }, "", ""},
		{"small shares together", func(f *WeekFacts) {
			f.Quarantined["unit-mismatch"], f.Quarantined["invalid-date"] = 100, 90
		}, HoldQuarantineShare, "190 of 12550 rows, most of them unit-mismatch (100)"},
		{"half of the rows of another week", func(f *WeekFacts) { f.Staged, f.Quarantined["outside-window"] = 100, 12000 }, "other-week row-drop", "12000 of 12100 rows"},
		{"some rows of another week", func(f *WeekFacts) { f.Quarantined["outside-window"] = 200 }, HoldQuarantineShare, "200 of 12560 rows, most of them outside-window (200)"},
		{"impossible prices", func(f *WeekFacts) { f.Quarantined["implausible-price"], f.Quarantined["over-range"] = 100, 100 }, HoldPriceRange, "200 of 12560 rows"},
		{"what the file showed stays first", func(f *WeekFacts) {
			f.Sheet = []Finding{{Code: HoldOtherWeek, Detail: "title 31/05/2026 to 06/06/2026"}}
			f.Quarantined["outside-window"], f.Staged = f.Staged, 0
		}, HoldOtherWeek, "title 31/05/2026 to 06/06/2026"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := usualWeek()
			tc.change(&facts)
			got := ReviewWeek(facts)
			codes := make([]string, 0, len(got.Findings))
			for _, finding := range got.Findings {
				codes = append(codes, finding.Code)
				if holds[finding.Code].Sentence == "" {
					t.Errorf("%q has no sentence", finding.Code)
				}
			}
			if strings.Join(codes, " ") != tc.want || got.Publish != (tc.want == "") {
				t.Fatalf("verdict = %+v", got)
			}
			if tc.want != "" && (got.Reason != codes[0] || got.Findings[0].Detail != tc.detail) {
				t.Errorf("reason %q, detail %q", got.Reason, got.Findings[0].Detail)
			}
		})
	}
}

// ANP leaves out a small state, or most of the natural gas, in some ordinary
// weeks. The week is published, and somebody is told.
func TestReviewWeekTellsWhatAnOrdinaryWeekLeavesOut(t *testing.T) {
	week := usualWeek()
	delete(week.Cities.States, "RR")
	week.lose("CNG", 0.83)
	got := ReviewWeek(week)
	if want := (Finding{Code: NoticeLessCoverage, Detail: "CNG: 51 rows, 300 before; no prices in RR"}); !got.Publish || !slices.Equal(got.Notices, []Finding{want}) {
		t.Errorf("verdict = %+v", got)
	}
	if got := ReviewWeek(usualWeek()); len(got.Notices) != 0 {
		t.Errorf("the usual week tells %+v", got.Notices)
	}
	// A held week says the same in its reason, once.
	week = usualWeek()
	week.lose("CNG", 1)
	if got := ReviewWeek(week); got.Publish || len(got.Notices) != 0 {
		t.Errorf("verdict = %+v", got)
	}
}

// B-BR-SOURCE-09: a label in no list is a new fuel only while the known ones keep
// their size.
func TestReviewWeekWithANewFuel(t *testing.T) {
	week := usualWeek()
	week.NewFuelRows = week.Staged / 20
	got := ReviewWeek(week)
	if !got.Publish || !slices.Equal(got.Notices, []Finding{{Code: NoticeNewProduct, Detail: "618 rows left out"}}) {
		t.Errorf("5%% of a new fuel: %+v", got)
	}
	week.lose("ETHANOL", 0.7)
	got = ReviewWeek(week)
	if got.Publish || !slices.Equal(Codes(got.Findings), []string{HoldProductGone, HoldQuarantineShare, HoldRowDrop}) || len(got.Notices) != 0 {
		t.Errorf("the label may be the ethanol that is gone: %+v", got)
	}
	week = usualWeek()
	week.lose("ETHANOL", 0.25)
	week.NewFuelRows = 1000
	if got = ReviewWeek(week); got.Publish || got.Reason != HoldQuarantineShare {
		t.Errorf("a quarter of the ethanol became the label: %+v", got)
	}
	first := WeekFacts{Staged: 95, NewFuelRows: 5}
	if got = ReviewWeek(first); got.Publish || got.Reason != HoldQuarantineShare {
		t.Errorf("without an older week: %+v", got)
	}
	first.Staged, first.NewFuelRows = 0, 5
	if got = ReviewWeek(first); got.Publish || got.Reason != HoldQuarantineShare || !slices.Contains(Codes(got.Findings), HoldEmpty) {
		t.Errorf("nothing but unknown labels: %+v", got)
	}
}
