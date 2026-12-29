package application

import (
	"sort"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
)

// MaxReplayPoints bounds one replay answer (EMP-GPS-009). The panel refuses an
// answer above 4 MiB and one point takes up to 240 bytes of JSON.
const MaxReplayPoints = 12_000

// Thin leaves out points until at most limit remain and counts them in
// OmittedCount. The kept points keep their order and values. These always stay:
// the first and the last, both sides of a gap, and both sides of a change
// between standing and moving. The others are spread by time, never more than
// GapThreshold apart, because a reader takes a longer silence for a gap. A trip
// that does not fit keeps only the sides of its gaps, and one that still does
// not fit, such as weeks of recording, is thinned evenly.
func (v *ReplayView) Thin(limit int) {
	n := len(v.Points)
	if n <= limit || limit < 2 {
		return
	}
	// A late segment has a higher sequence than newer points.
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return v.Points[order[i]].At.Before(v.Points[order[j]].At) })
	at := make([]time.Time, n)
	for i, p := range order {
		at[i] = v.Points[p].At
	}
	edges := v.gapSides(order, at)
	marks := append([]bool(nil), edges...)
	for i := 1; i < n; i++ {
		if motion(v.Points[order[i]]) != motion(v.Points[order[i-1]]) {
			marks[i-1], marks[i] = true, true
		}
	}
	kept := spaced(at, marks, limit)
	if len(kept) > limit {
		kept = spaced(at, edges, limit)
	}
	if len(kept) > limit {
		for i := range limit {
			kept[i] = kept[i*(len(kept)-1)/(limit-1)]
		}
		kept = kept[:limit]
	}
	keep := make([]bool, n)
	for _, i := range kept {
		keep[order[i]] = true
	}
	points := make([]ReplayPoint, 0, len(kept))
	for i, p := range v.Points {
		if keep[i] {
			points = append(points, p)
		}
	}
	v.Points, v.OmittedCount = points, n-len(points)
}

// motion separates standing, moving and unknown speed.
func motion(p ReplayPoint) int {
	switch {
	case p.Speed == nil:
		return -1
	case *p.Speed == 0:
		return 0
	}
	return 1
}

// gapSides marks the neighbours of every interruption: a silence, a change of
// precision, a reported gap and a change of the session state.
func (v *ReplayView) gapSides(order []int, at []time.Time) []bool {
	marks := make([]bool, len(at))
	for i := 1; i < len(at); i++ {
		if at[i].Sub(at[i-1]) > domain.GapThreshold || v.Points[order[i]].Coarse != v.Points[order[i-1]].Coarse {
			marks[i-1], marks[i] = true, true
		}
	}
	around := func(instant time.Time) {
		i := sort.Search(len(at), func(i int) bool { return !at[i].Before(instant) })
		if i > 0 {
			marks[i-1] = true
		}
		if i < len(at) {
			marks[i] = true
		}
	}
	for _, g := range v.Gaps {
		around(g.From)
		around(g.To)
	}
	if v.Session != nil {
		for _, t := range v.Session.Transitions {
			around(t.At)
		}
	}
	return marks
}

// spaced picks every marked point and the fewest others for the smallest
// spacing, in whole seconds up to GapThreshold, that fits the limit. The result
// is above the limit when not even the widest spacing fits.
func spaced(at []time.Time, marks []bool, limit int) []int {
	pick := func(step time.Duration) []int {
		kept := []int{0}
		for i, last := 1, 0; i < len(at); i++ {
			if marks[i] || i == len(at)-1 || at[i+1].Sub(at[last]) > step {
				kept, last = append(kept, i), i
			}
		}
		return kept
	}
	widest := int(domain.GapThreshold / time.Second)
	step := 1 + sort.Search(widest-1, func(s int) bool { return len(pick(time.Duration(s+1)*time.Second)) <= limit })
	return pick(time.Duration(step) * time.Second)
}
