package client

import "testing"

func TestActivityIsScopedToObservedTerm(t *testing.T) {
	const max = 1<<53 - 1
	for _, a := range []Activity{{}, {Since: 1}, {Since: 8, Replays: max, Refusals: max, QuotaExceeded: 1, RateLimited: max - 1}, {Since: 9, Refusals: 12, RateLimited: 1, QuotaExceeded: 3}} {
		if !a.Valid(1, 10) {
			t.Fatal("valid activity rejected", a)
		}
	}
	for _, a := range []Activity{
		{Since: 1}, {Since: 10}, {Since: -1}, {Replays: 1}, {Refusals: 1},
		{Since: 2, Replays: -1}, {Since: 2, Refusals: -1}, {Since: 2, QuotaExceeded: -1}, {Since: 2, RateLimited: -1},
		{Since: 2, Replays: max + 1}, {Since: 2, Refusals: max + 1}, {Since: 2, Refusals: 1, QuotaExceeded: 1, RateLimited: 1},
		{Since: 2, Refusals: max, QuotaExceeded: 1 << 62, RateLimited: 1 << 62},
	} {
		if a.Valid(2, 10) {
			t.Fatal("invalid activity accepted", a)
		}
	}
}
