package domain

import (
	"math"
	"testing"
)

// B-BR-COIN-03: only a VERIFIED fix within 150 m plus its accuracy is NEAR.
func TestPresenceBand(t *testing.T) {
	for name, c := range map[string]struct {
		fix      Fix
		pinned   bool
		distance float64
		want     Presence
	}{
		"at the pin":                     {Fix{true, 10}, true, 0, Near},
		"exactly at the edge":            {Fix{true, 10}, true, 160, Near},
		"just outside":                   {Fix{true, 10}, true, 160.01, Far},
		"widest accuracy":                {Fix{true, 100}, true, 250, Near},
		"too coarse to prove":            {Fix{true, 100.01}, true, 0, Unknown},
		"another city":                   {Fix{true, 10}, true, 90000, Far},
		"not verified":                   {Fix{false, 10}, true, 0, Unknown},
		"no pin":                         {Fix{true, 10}, false, 0, NoPin},
		"no pin and not verified":        {Fix{false, 10}, false, 0, Unknown},
		"accuracy is not a number":       {Fix{true, math.NaN()}, true, 0, Unknown},
		"accuracy below zero":            {Fix{true, -1}, true, 0, Unknown},
		"distance is not a number":       {Fix{true, 10}, true, math.NaN(), Unknown},
		"distance below zero":            {Fix{true, 10}, true, -1, Unknown},
		"distance without an end":        {Fix{true, 10}, true, math.Inf(1), Far},
		"accuracy without an end":        {Fix{true, math.Inf(1)}, true, 0, Unknown},
		"the zero fix proves no place":   {Fix{}, true, 0, Unknown},
		"the zero fix without a pin too": {Fix{}, false, 0, Unknown},
	} {
		if got := Band(c.fix, c.pinned, c.distance); got != c.want {
			t.Errorf("%s: got %s want %s", name, got, c.want)
		}
	}
}
