// Package domain owns Pauta affiliate referral and centavo rules.
package domain

import (
	"errors"
	"regexp"
	"strings"
)

// ErrInvalid intentionally does not reveal partner existence or ownership.
var ErrInvalid = errors.New("pauta affiliate: invalid referral or amount")

var codePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{2,22}[A-Za-z0-9]$`)

func Code(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if !codePattern.MatchString(value) {
		return "", ErrInvalid
	}
	return strings.ToUpper(value), nil
}

func ValidRate(bps int32) bool { return bps >= 1 && bps <= 10000 }

// Commission rounds down once on the remaining basis. The eight-digit
// centavo bound also keeps multiplication safe on all platforms.
func Commission(gross, refunded int64, bps int32) (int64, error) {
	if gross <= 0 || gross > 99999999 || refunded < 0 || refunded > gross || !ValidRate(bps) {
		return 0, ErrInvalid
	}
	return (gross - refunded) * int64(bps) / 10000, nil
}
