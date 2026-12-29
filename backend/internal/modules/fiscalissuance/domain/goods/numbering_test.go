package goods

import (
	"math"
	"testing"
)

// B-BR-FIS-039. Numbering never wraps or skips to an available number.
func TestModel55Numbering(t *testing.T) {
	for _, p := range []Numbering{{1, 1, 1, 1}, {7, 7, 42, 42}, {7, 8, 42, 43}, {1, 999999999, 1, 999999999999999}} {
		if !p.Valid() || !p.Next(p.Number, p.Lot) {
			t.Fatal("approved range denied")
		}
		for _, change := range []int64{-1, 1} {
			if p.Next(p.Number+change, p.Lot) || p.Next(p.Number, p.Lot+change) {
				t.Fatal("number or lot skipped or repeated")
			}
		}
	}
	for _, p := range []Numbering{{}, {0, 1, 1, 1}, {1, 1, 0, 1}, {1, 1, 1, -1}, {2, 1, 1, 1}, {1, 1, 2, 1},
		{1, 1000000000, 1, 1}, {1, 1, 1, 1000000000000000}, {1, math.MaxInt64, 1, 1}, {1, 1, 1, math.MaxInt64}} {
		if p.Valid() || p.Next(p.Number, p.Lot) {
			t.Fatal("bad range passed")
		}
	}
}
