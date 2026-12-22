package domain

import (
	"errors"
	"math"
	"testing"
)

func TestReferralCode(t *testing.T) {
	for _, raw := range []string{"AAA", " ABC ", "-ABC", "ABC-", "AB%C", "ABCＤ", "x@ab", "A-B-C-D-E-F-G-H-I-J-K-L-M", "abc\n7", "KETO"} {
		if _, err := Code(raw); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted %q", raw)
		}
	}
	if got, err := Code("  boas-90  "); err != nil || got != "BOAS-90" {
		t.Errorf("%q %v", got, err)
	}
}

func TestCommissionRoundDownOnRemainingBasis(t *testing.T) {
	for _, v := range []struct {
		gross, refund int64
		bps           int32
		want          int64
	}{
		{9900, 0, 1000, 990}, {9900, 1901, 1000, 799}, {9900, 9900, 1000, 0},
		{1, 0, 1, 0}, {1, 0, 10000, 1}, {99999999, 1, 10000, 99999998},
		{0, 0, 5, -1}, {10, 1, 0, -1}, {10, 1, 10001, -1}, {10, -1, 1, -1}, {10, 11, 1, -1},
		{math.MaxInt64, 0, 1, -1},
	} {
		got, err := Commission(v.gross, v.refund, v.bps)
		if v.want < 0 {
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("accepted %+v", v)
			}
		} else if got != v.want || err != nil {
			t.Errorf("%+v got %d %v", v, got, err)
		}
	}
}
