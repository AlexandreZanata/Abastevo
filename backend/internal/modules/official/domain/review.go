package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Limits of the content of a week (B-BR-SOURCE-10). A comparison needs enough
// rows on the older side: with fewer, an ordinary week looks like a change.
const (
	MinComparableRows   = 100
	MinProductShare     = 0.40 // of the rows of the older week
	UsualProductShare   = 0.80 // under this, a new label may be an old fuel
	MaxPriceChange      = 0.25
	MinStateRows        = 10
	MinComparableCities = 50
	MaxCityDropShare    = 0.20
	MaxUnknownCityShare = 0.02
)

// Row reasons that have a reason of their own when many rows share them.
const (
	RowOutsideWeek      = "outside-window"
	RowDateOrder        = "date-order"
	RowUnitMismatch     = "unit-mismatch"
	RowAmbiguousProduct = "ambiguous-product"
	RowImplausiblePrice = "implausible-price"
	RowOverRange        = "over-range"
	RowUnknownProduct   = "unknown-fuel-label"
)

// FuelChange compares one fuel with the older week.
type FuelChange struct {
	Product        string
	Rows, BaseRows int64
	// Unlisted rows of the new week have no price here (B-BR-HIST-03).
	Unlisted int64
	// Median prices of the fuel in the two weeks, in thousandths of a real.
	Median, BaseMedian float64
	// Pairs counts the stations of both weeks, and PairRatio is the median of the
	// new price of each one over its older price.
	Pairs     int64
	PairRatio float64
}

func (f FuelChange) size() int64 { return f.Rows + f.Unlisted }

// ratio is the change of the price, taken from the same stations when there are
// enough of them.
func (f FuelChange) ratio() (ratio float64, comparable bool) {
	switch {
	case f.Pairs >= MinComparableRows && f.PairRatio > 0:
		return f.PairRatio, true
	case f.Rows >= MinComparableRows && f.BaseRows >= MinComparableRows && f.BaseMedian > 0:
		return f.Median / f.BaseMedian, true
	}
	return 0, false
}

// Coverage says where the rows of a week are.
type Coverage struct {
	Rows        int64 // with a known city
	UnknownRows int64
	Cities      int
	States      map[string]int64 // rows by the letters of the state
}

// WeekFacts is what a review knows about one staged week.
type WeekFacts struct {
	// Sheet holds what the file itself already showed, such as another title.
	Sheet []Finding
	// Staged rows can be published. Unlisted ones are valid rows of sellers out of
	// the directory: part of the sheet, and never enough to publish it.
	Staged, Unlisted int64
	Quarantined      map[string]int64 // rows by reason
	NewFuelRows      int64            // rows with a label in no list
	// The older week: the published one of the same dates, or the last before it.
	HasBase  bool
	BaseRows int64
	Fuels    []FuelChange
	// Cities is nil when the caller does not know them, BaseCities when the older
	// week has no city averages.
	Cities, BaseCities *Coverage
}

// ReviewWeek decides whether a staged week may be published, and says every
// reason against it. New fuels are left out of the count, and told, while every
// known fuel keeps its usual size.
func ReviewWeek(f WeekFacts) Verdict {
	var verdict Verdict
	findings := slices.Clone(f.Sheet)
	add := func(code, detail string, args ...any) {
		if !slices.ContainsFunc(findings, func(old Finding) bool { return old.Code == code }) {
			findings = append(findings, Finding{Code: code, Detail: fmt.Sprintf(detail, args...)})
		}
	}
	aside := map[string]int64{}
	for reason, rows := range f.Quarantined {
		aside[reason] = rows
	}
	if f.NewFuelRows > 0 {
		if f.fuelsKeepTheirSize() {
			verdict.Notices = []Finding{{Code: NoticeNewProduct, Detail: fmt.Sprintf("%d rows left out", f.NewFuelRows)}}
		} else {
			aside[RowUnknownProduct] += f.NewFuelRows
		}
	}
	total := f.Staged + f.Unlisted + sum(aside)
	for _, group := range []struct {
		code    string
		share   float64
		reasons []string
	}{
		{HoldOtherWeek, 0.5, []string{RowOutsideWeek}},
		{HoldDateOrder, MaxQuarantineShare, []string{RowDateOrder}},
		{HoldUnitMismatch, MaxQuarantineShare, []string{RowUnitMismatch}},
		{HoldAmbiguousProduct, MaxQuarantineShare, []string{RowAmbiguousProduct}},
		{HoldPriceRange, MaxQuarantineShare, []string{RowImplausiblePrice, RowOverRange}},
	} {
		var rows int64
		for _, reason := range group.reasons {
			rows += aside[reason]
		}
		if over(rows, total, group.share) {
			add(group.code, "%d of %d rows", rows, total)
			for _, reason := range group.reasons {
				delete(aside, reason)
			}
		}
	}
	if rest := sum(aside); over(rest, total, MaxQuarantineShare) {
		add(HoldQuarantineShare, "%d of %d rows%s", rest, total, mostly(aside))
	}
	switch {
	case f.Staged > 0:
		f.compare(add)
	case !slices.ContainsFunc(findings, func(found Finding) bool { return !holds[found.Code].Acceptable }):
		add(HoldEmpty, "") // Otherwise the reason of the empty week is already there.
	}
	if len(findings) > 0 {
		return Verdict{Reason: findings[0].Code, Findings: findings, Notices: verdict.Notices}
	}
	verdict.Publish = true
	return verdict
}

func (f WeekFacts) compare(add func(code, detail string, args ...any)) {
	if f.HasBase && over(f.BaseRows-f.Staged, f.BaseRows, MaxRowDropShare) {
		add(HoldRowDrop, "%d rows, %d before", f.Staged, f.BaseRows)
	}
	var gone, moved []string
	for _, fuel := range f.Fuels {
		if fuel.BaseRows >= MinComparableRows && under(fuel.size(), fuel.BaseRows, MinProductShare) {
			gone = append(gone, fmt.Sprintf("%s: %d rows, %d before", fuel.Product, fuel.size(), fuel.BaseRows))
		}
		if ratio, ok := fuel.ratio(); ok && math.Abs(ratio-1) > MaxPriceChange {
			moved = append(moved, fmt.Sprintf("%s: %+.0f%%", fuel.Product, 100*(ratio-1)))
		}
	}
	if len(gone) > 0 {
		add(HoldProductGone, "%s", strings.Join(gone, ", "))
	}
	if len(moved) > 0 {
		add(HoldPriceJump, "%s", strings.Join(moved, ", "))
	}
	if f.Cities == nil {
		return
	}
	if all := f.Cities.Rows + f.Cities.UnknownRows; all >= MinComparableRows && over(f.Cities.UnknownRows, all, MaxUnknownCityShare) {
		add(HoldCitiesUnknown, "%d of %d rows", f.Cities.UnknownRows, all)
	}
	if f.BaseCities == nil {
		return
	}
	var missing []string
	for state, rows := range f.BaseCities.States {
		if rows >= MinStateRows && f.Cities.States[state] == 0 {
			missing = append(missing, state)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		add(HoldStatesMissing, "%s", strings.Join(missing, ", "))
	}
	if before := f.BaseCities.Cities; before >= MinComparableCities && over(int64(before-f.Cities.Cities), int64(before), MaxCityDropShare) {
		add(HoldCitiesDrop, "%d cities, %d before", f.Cities.Cities, before)
	}
}

// fuelsKeepTheirSize tells whether a new label can only be a new fuel. Without an
// older week nothing says so.
func (f WeekFacts) fuelsKeepTheirSize() bool {
	compared := false
	for _, fuel := range f.Fuels {
		if fuel.BaseRows < MinComparableRows {
			continue
		}
		if under(fuel.size(), fuel.BaseRows, UsualProductShare) {
			return false
		}
		compared = true
	}
	return f.HasBase && compared
}

// DependsOnBase tells whether a refusal may end when the week is compared with
// another older week. The other reasons are in the file itself.
func DependsOnBase(findings []Finding) bool {
	for _, code := range []string{HoldQuarantineShare, HoldRowDrop, HoldProductGone, HoldPriceJump, HoldStatesMissing, HoldCitiesDrop} {
		if slices.ContainsFunc(findings, func(found Finding) bool { return found.Code == code }) {
			return true
		}
	}
	return false
}

// The shares are strict on both sides: a limit that is met exactly passes.
func over(part, whole int64, share float64) bool {
	return whole > 0 && float64(part)/float64(whole) > share
}

func under(part, whole int64, share float64) bool {
	return whole > 0 && float64(part)/float64(whole) < share
}

func sum(rows map[string]int64) int64 {
	var n int64
	for _, count := range rows {
		n += count
	}
	return n
}

// mostly names the reason with the most rows.
func mostly(rows map[string]int64) string {
	var top string
	for reason, count := range rows {
		if reason != "" && (count > rows[top] || count == rows[top] && reason < top || top == "") {
			top = reason
		}
	}
	if top == "" {
		return ""
	}
	return fmt.Sprintf(", most of them %s (%d)", top, rows[top])
}
