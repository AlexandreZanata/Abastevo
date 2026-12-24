package domain

import "testing"

func TestSeriesMeanNeedsFiveSellers(t *testing.T) {
	for _, c := range []struct {
		stations, sum, mean int64
		ok                  bool
	}{{0, 0, 0, false}, {4, 16000, 0, false}, {5, 20000, 4000, true}, {6, 25200, 4200, true}, {6, 25203, 4201, true}, {6, 25202, 4200, true}} {
		if mean, ok := SeriesMean(c.stations, c.sum); mean != c.mean || ok != c.ok {
			t.Errorf("SeriesMean(%d, %d) = %d, %t", c.stations, c.sum, mean, ok)
		}
	}
}
