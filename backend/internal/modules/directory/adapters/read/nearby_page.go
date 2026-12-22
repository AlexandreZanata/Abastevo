package read

import (
	"bytes"
	"math"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

// The WGS 84 ellipsoid, the surface PostGIS measures a geography on.
const (
	equatorM   = 6378137.0
	flattening = 1 / 298.257223563
	poleM      = equatorM * (1 - flattening)
	eccentric2 = flattening * (2 - flattening)
)

// surfacePoint is a position as metres from the centre of the Earth.
type surfacePoint struct{ x, y, z float64 }

func surfaceAt(lat, lon float64) surfacePoint {
	sinLat, cosLat := math.Sincos(lat * math.Pi / 180)
	sinLon, cosLon := math.Sincos(lon * math.Pi / 180)
	n := equatorM / math.Sqrt(1-eccentric2*sinLat*sinLat)
	return surfacePoint{n * cosLat * cosLon, n * cosLat * sinLon, n * (1 - eccentric2) * sinLat}
}

func (p surfacePoint) chord2(q surfacePoint) float64 {
	dx, dy, dz := q.x-p.x, q.y-p.y, q.z-p.z
	return dx*dx + dy*dy + dz*dz
}

// distanceM is the length of the geodesic between two positions, in the steps
// of 10 nanometres that ST_Distance answers with. The arc over the straight
// line follows from how much the surface curves in that direction halfway:
// arc = chord * (1 + h/24 + 3h²/640) with h = (chord * curvature)². Within the
// 15 km of a nearby search it stays one step from PostGIS, which cannot be
// reproduced to the last digit because it depends on the C library.
func (p surfacePoint) distanceM(q surfacePoint) float64 {
	dx, dy, dz := q.x-p.x, q.y-p.y, q.z-p.z
	flat2, axis2 := dx*dx+dy*dy, dz*dz
	chord2 := flat2 + axis2
	if chord2 == 0 {
		return 0
	}
	mx, my, mz := (p.x+q.x)/2, (p.y+q.y)/2, (p.z+q.z)/2
	const a2, b2 = equatorM * equatorM, poleM * poleM
	curvature := (flat2/a2 + axis2/b2) / chord2 / math.Sqrt((mx*mx+my*my)/(a2*a2)+mz*mz/(b2*b2))
	h := chord2 * curvature * curvature
	return math.Round(math.Sqrt(chord2)*(1+h/24+3*h*h/640)*1e8) / 1e8
}

// ranked is a station at its place in a nearby answer.
type ranked struct {
	distanceM float64
	id        [16]byte
	at        int // where the caller finds the station
}

func compareRanked(a, b ranked) int {
	switch {
	case a.distanceM < b.distanceM:
		return -1
	case a.distanceM > b.distanceM:
		return 1
	}
	return bytes.Compare(a.id[:], b.id[:])
}

// nearbyPage picks one page out of any set of candidates that holds all its
// stations. The database and the index both answer through it, so their pages
// cannot differ.
type nearbyPage struct {
	origin  surfacePoint
	radiusM float64
	limit   int
	after   *ranked
	best    []ranked // the closest limit+1 so far, in order
	reach2  float64  // no straight line longer than this can enter
}

func newNearbyPage(f application.NearbyFilter) (*nearbyPage, error) {
	page := &nearbyPage{
		origin: surfaceAt(f.Lat, f.Lon), radiusM: float64(f.RadiusM), limit: f.Limit,
		best: make([]ranked, 0, f.Limit+2),
	}
	page.shrink(page.radiusM)
	if f.HasCursor {
		id, err := mustUUID(f.AfterID)
		if err != nil {
			return nil, err
		}
		page.after = &ranked{distanceM: f.AfterDist, id: id.Bytes}
	}
	return page, nil
}

// shrink leaves a millimetre for rounding; the geodesic is never shorter than
// the straight line.
func (p *nearbyPage) shrink(distanceM float64) { p.reach2 = (distanceM + 0.001) * (distanceM + 0.001) }

func (p *nearbyPage) offer(position surfacePoint, id [16]byte, at int) {
	if p.origin.chord2(position) > p.reach2 {
		return
	}
	candidate := ranked{distanceM: p.origin.distanceM(position), id: id, at: at}
	if candidate.distanceM > p.radiusM || p.after != nil && compareRanked(candidate, *p.after) <= 0 {
		return
	}
	place, _ := slices.BinarySearchFunc(p.best, candidate, compareRanked)
	if place > p.limit {
		return
	}
	p.best = slices.Insert(p.best, place, candidate)
	if len(p.best) > p.limit {
		p.best = p.best[:p.limit+1]
		p.shrink(p.best[p.limit].distanceM)
	}
}

// stations returns the page and the key of the next one, empty on the last.
func (p *nearbyPage) stations() ([]ranked, string) {
	if len(p.best) <= p.limit {
		return p.best, ""
	}
	last := p.best[p.limit-1]
	return p.best[:p.limit], strconv.FormatFloat(last.distanceM, 'g', -1, 64) + ":" + uuidString(pgtype.UUID{Bytes: last.id, Valid: true})
}

// appendJSONNumber writes a finite number the way encoding/json does.
func appendJSONNumber(dst []byte, number float64) []byte {
	if size := math.Abs(number); size != 0 && (size < 1e-6 || size >= 1e21) {
		start := len(dst)
		dst = strconv.AppendFloat(dst, number, 'e', -1, 64)
		// 1e-08 is written 1e-8.
		if n := len(dst); n-start >= 4 && dst[n-4] == 'e' && dst[n-2] == '0' {
			dst[n-2] = dst[n-1]
			dst = dst[:n-1]
		}
		return dst
	}
	return strconv.AppendFloat(dst, number, 'f', -1, 64)
}
