package domain

import (
	"math"
	"time"
)

// StopSample names a precise fix in an immutable phone segment. Seq is the
// device sequence and Ord is the original 1-based array index.
type StopSample struct {
	TrackFix
	Seq, Ord int32
}

func (f StopSample) point() Point { return Point{Lat: f.Lat, Lon: f.Lon} }
func (f StopSample) Precise() bool {
	return !f.Coarse && f.Accuracy >= 0 && f.Accuracy <= MaxPreciseAccuracyMetres && validPoint(f.point())
}

// StopCheckpoint summarizes the suffix within range of Last. Boundary is
// the preceding out-of-range fix. Radius bounds that entire suffix around
// Anchor. A forward re-anchor invalidates this bound for later extensions.
type StopCheckpoint struct {
	redacted
	Anchor, Last, Boundary StopSample
	Radius                 float64
}

func (s StopCheckpoint) Alert(trip, session, unit string, now time.Time, threshold int64) (*OperationalAlert, error) {
	if s.Last.Seq == 0 {
		return nil, ValidateLongStopThreshold(threshold)
	}
	return EvaluateLongStop(trip, session, unit, []TrackFix{s.Anchor.TrackFix, s.Last.TrackFix}, now, threshold)
}

// RebuildStop takes chronological fixes. The caller may stop reading older
// segments once a boundary has been found and all overlaps are exhausted.
func RebuildStop(fixes []StopSample) StopCheckpoint {
	var out StopCheckpoint
	start := len(fixes)
	for i := len(fixes) - 1; i >= 0; i-- {
		f := fixes[i]
		if !f.Precise() {
			continue
		}
		if out.Last.Seq == 0 {
			out.Last = f
		}
		if Metres(f.point(), out.Last.point()) > float64(LongStopRadiusMetres) {
			out.Boundary = f
			break
		}
		out.Anchor = f
		start = i
	}
	for i := start + 1; i < len(fixes); i++ {
		f := fixes[i]
		if !f.Precise() {
			continue
		}
		d := Metres(out.Anchor.point(), f.point())
		if d > float64(LongStopRadiusMetres) {
			out.Anchor = f
			out.Radius = float64(LongStopRadiusMetres) + 1
		} else {
			out.Radius = math.Max(out.Radius, d)
		}
	}
	return out
}

// Advance proves the old suffix still applies before extending it. A fix
// inside its time range or an ambiguous distance requests a bounded replay.
func (s StopCheckpoint) Advance(batch []StopSample) (StopCheckpoint, bool) {
	if s.Last.Seq == 0 {
		return RebuildStop(batch), true
	}
	var latest StopSample
	for _, f := range batch {
		if !f.Precise() || (s.Boundary.Seq != 0 && f.At.Before(s.Boundary.At)) {
			continue
		}
		if !f.At.After(s.Last.At) {
			return StopCheckpoint{}, false
		}
		latest = f
	}
	if latest.Seq == 0 {
		return s, true
	}
	const radius = float64(LongStopRadiusMetres)
	if Metres(s.Last.point(), latest.point()) > radius {
		// Last is a boundary (or a still newer batch sample is).
		tail := make([]StopSample, 1, len(batch)+1)
		tail[0] = s.Last
		for _, fix := range batch {
			if fix.At.After(s.Last.At) {
				tail = append(tail, fix)
			}
		}
		return RebuildStop(tail), true
	}
	// The spherical triangle inequality lets the common stationary case
	// extend in O(batch size) even when consecutive fixes jitter.
	if s.Radius+Metres(s.Anchor.point(), latest.point()) >= radius-1e-6 ||
		(s.Boundary.Seq != 0 && Metres(s.Boundary.point(), latest.point()) <= radius) {
		return StopCheckpoint{}, false
	}
	for _, f := range batch {
		if !f.Precise() || !f.At.After(s.Last.At) {
			continue
		}
		d := Metres(s.Anchor.point(), f.point())
		if d > radius || Metres(latest.point(), f.point()) > radius {
			return StopCheckpoint{}, false
		}
		s.Radius = math.Max(s.Radius, d)
	}
	s.Last = latest
	return s, true
}
