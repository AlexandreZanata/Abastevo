package domain

import "math"

// Distance rule of B-BR-COIN-03.
const (
	NearRadiusM  = 150.0
	MaxAccuracyM = 100.0
)

// Fix is what the community location rules said about the phone's position,
// without the position itself.
type Fix struct {
	// Verified: the server recomputed the verdict and it is VERIFIED.
	Verified  bool
	AccuracyM float64
}

// Usable reports whether the fix can prove a place at all.
func (f Fix) Usable() bool {
	return f.Verified && !math.IsNaN(f.AccuracyM) && f.AccuracyM >= 0 && f.AccuracyM <= MaxAccuracyM
}

// Band turns a fix and its distance to the station pin into the only thing
// the receipt keeps (B-BR-COIN-03). Without a usable fix it is always UNKNOWN,
// also at a station without a pin: a refused location never earns coins there.
func Band(f Fix, pinned bool, distanceM float64) Presence {
	switch {
	case !f.Usable():
		return Unknown
	case !pinned:
		return NoPin
	case math.IsNaN(distanceM) || distanceM < 0:
		return Unknown
	case distanceM <= NearRadiusM+f.AccuracyM:
		return Near
	default:
		return Far
	}
}
