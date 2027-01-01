package event

import (
	"fmt"
	"time"
)

// DisposalRule holds the reviewed parameters for unused numbers.
type DisposalRule struct {
	Model    string
	LastDay  int // Last accepted day of the month after the gap.
	MaxRange int
	Review
}

// Gap is an unused range inside one series. Unused must come from the number
// journal: the last stage of each number is ABANDONED, so it was never sent,
// or REJECTED, so the authority proved that it did not store the document.
type Gap struct {
	private
	Issuer, Model       string
	Series, First, Last int
	BrokenAt            time.Time
	Unused              Fact
	Reason              string
}

// Disposal is an admitted request. Only Dispose creates a usable value.
type Disposal struct {
	private
	gap Gap
}

func (d Disposal) Valid() bool { return d.gap.Issuer != "" }
func (d Disposal) Gap() Gap    { return d.gap }
func (d Disposal) Year() int   { return d.gap.BrokenAt.In(mt).Year() % 100 }
func (d Disposal) ID() string {
	return DisposalID(d.Year(), d.gap.Issuer, d.gap.Model, d.gap.Series, d.gap.First, d.gap.Last)
}

// DisposalID composes the 43-character signed identifier (MOC field DP04).
func DisposalID(year int, issuer, model string, series, first, last int) string {
	return fmt.Sprintf("ID51%02d%s%s%03d%09d%09d", year, issuer, model, series, first, last)
}

// Dispose applies B-BR-FIS-164. Ajuste SINIEF 07/05 clause 14 and 19/16
// clause 16 end the term on the tenth day of the following month. MOC rule
// I04 limits a request to 10,000 numbers.
func Dispose(g Gap, rule DisposalRule, now time.Time) (Disposal, error) {
	if (rule.Model != "55" && rule.Model != "65") || g.Model != rule.Model || rule.LastDay < 1 || rule.LastDay > 10 ||
		rule.MaxRange < 1 || rule.MaxRange > 10_000 || !rule.active(now) {
		return Disposal{}, Unreviewed
	}
	if !company(g.Issuer) {
		return Disposal{}, BadKey
	}
	if g.Unused != Yes {
		return Disposal{}, BadState
	}
	if g.Series < 1 || g.Series > 889 || g.First < 1 || g.First > g.Last || g.Last > 999_999_999 || g.Last-g.First >= rule.MaxRange {
		return Disposal{}, BadRange
	}
	if g.BrokenAt.IsZero() || g.BrokenAt.After(now) {
		return Disposal{}, BadTime
	}
	broken := g.BrokenAt.In(mt)
	if !now.Before(time.Date(broken.Year(), broken.Month()+1, rule.LastDay+1, 0, 0, 0, 0, mt)) {
		return Disposal{}, Late
	}
	if !Text(g.Reason, 15, 255) {
		return Disposal{}, BadText
	}
	return Disposal{gap: g}, nil
}
