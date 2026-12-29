package tax

import (
	"math/big"
	"strings"
	"time"
)

// Code is a stable refusal reason. An unsupported fact never becomes zero.
type Code string

const (
	InvalidInput         Code = "INVALID_INPUT"
	OutOfRange           Code = "OUT_OF_RANGE"
	PrecisionLoss        Code = "PRECISION_LOSS"
	NoRate               Code = "NO_RATE"
	NoWindow             Code = "NO_WINDOW"
	NoBand               Code = "NO_BAND"
	OverlappingValidity  Code = "OVERLAPPING_VALIDITY"
	Unreviewed           Code = "UNREVIEWED"
	UndecidedCollection  Code = "UNDECIDED_COLLECTION"
	UnsupportedDate      Code = "UNSUPPORTED_DATE"
	UnsupportedRegime    Code = "UNSUPPORTED_REGIME"
	UnsupportedTreatment Code = "UNSUPPORTED_TREATMENT"
	TaxedUpstream        Code = "TAXED_UPSTREAM"
	UnitMismatch         Code = "UNIT_MISMATCH"
	NegativeBase         Code = "NEGATIVE_BASE"
	NegativeNet          Code = "NEGATIVE_NET"
	ConflictingRule      Code = "CONFLICTING_RULE"
	BelowISSFloor        Code = "BELOW_ISS_FLOOR"
	NotPermitted         Code = "NOT_PERMITTED"
	StartOfActivity      Code = "START_OF_ACTIVITY"
	AboveSublimit        Code = "ABOVE_SUBLIMIT"
	MissingComponent     Code = "MISSING_COMPONENT"
)

// Refusal names the field that stopped the calculation, never its value.
type Refusal struct {
	Code  Code
	Field string
}

func (r *Refusal) Error() string { return "fiscal tax: " + string(r.Code) + " at " + r.Field }

func refuse(code Code, field string) error { return &Refusal{Code: code, Field: field} }

type (
	// Money is an amount in centavos.
	Money int64
	// Rate is a percentage with six decimals. One percent is 1,000,000.
	Rate int64
	// Quantity has four decimals.
	Quantity int64
	// UnitRate is an amount in reais per unit with six decimals.
	UnitRate int64
)

const (
	MaxMoney    Money    = 1_000_000_000_000
	OnePercent  Rate     = 1_000_000
	Whole       Rate     = 100 * OnePercent
	MaxQuantity Quantity = 100_000_000_000
	MaxUnitRate UnitRate = 1_000_000_000_000
)

func (m Money) valid() bool    { return m >= 0 && m <= MaxMoney }
func (r Rate) valid() bool     { return r >= 0 && r <= Whole }
func (q Quantity) valid() bool { return q >= 0 && q <= MaxQuantity }
func (u UnitRate) valid() bool { return u >= 0 && u <= MaxUnitRate }

// ParseRate reads a plain percentage such as 10.4 without precision loss.
func ParseRate(text string) (Rate, error) {
	v, err := parse(text, 6, int64(Whole))
	return Rate(v), err
}

// ParseQuantity reads a plain quantity with at most four decimals.
func ParseQuantity(text string) (Quantity, error) {
	v, err := parse(text, 4, int64(MaxQuantity))
	return Quantity(v), err
}

// ParseUnitRate reads reais per unit with at most six decimals.
func ParseUnitRate(text string) (UnitRate, error) {
	v, err := parse(text, 6, int64(MaxUnitRate))
	return UnitRate(v), err
}

func parse(text string, decimals int, limit int64) (int64, error) {
	whole, fraction, point := strings.Cut(text, ".")
	if whole == "" || point && fraction == "" || len(whole) > 1 && whole[0] == '0' {
		return 0, refuse(InvalidInput, "number")
	}
	for _, digit := range whole + fraction {
		if digit < '0' || digit > '9' {
			return 0, refuse(InvalidInput, "number")
		}
	}
	if len(fraction) > decimals {
		return 0, refuse(PrecisionLoss, "number")
	}
	if len(whole) > 12 {
		return 0, refuse(OutOfRange, "number")
	}
	var v int64
	for _, digit := range whole + fraction + strings.Repeat("0", decimals-len(fraction)) {
		v = v*10 + int64(digit-'0')
	}
	if v > limit {
		return 0, refuse(OutOfRange, "number")
	}
	return v, nil
}

// Rounding is mandatory. No reviewed source fixes a universal default.
type Rounding string

const (
	HalfUp   Rounding = "HALF_UP"
	HalfEven Rounding = "HALF_EVEN"
	Down     Rounding = "DOWN"
	// exact refuses a remainder. Callers cannot select it.
	exact Rounding = "EXACT"
)

func (r Rounding) valid() bool { return r == HalfUp || r == HalfEven || r == Down }

// divide rounds a nonnegative fraction to an integer.
func divide(numerator, denominator *big.Int, mode Rounding) (int64, error) {
	if numerator.Sign() < 0 || denominator.Sign() <= 0 {
		return 0, refuse(InvalidInput, "fraction")
	}
	quotient, remainder := new(big.Int).QuoRem(numerator, denominator, new(big.Int))
	half := new(big.Int).Lsh(remainder, 1).Cmp(denominator)
	up := false
	switch mode {
	case HalfUp:
		up = half >= 0
	case HalfEven:
		up = half > 0 || half == 0 && quotient.Bit(0) == 1
	case Down:
	case exact:
		if remainder.Sign() != 0 {
			return 0, refuse(PrecisionLoss, "fraction")
		}
	default:
		return 0, refuse(InvalidInput, "rounding")
	}
	if up {
		quotient.Add(quotient, big.NewInt(1))
	}
	if !quotient.IsInt64() {
		return 0, refuse(OutOfRange, "fraction")
	}
	return quotient.Int64(), nil
}

// Date is a civil date in the legal time zone, YYYY-MM-DD. The caller
// converts the taxable instant before it reaches this package.
type Date string

const (
	firstDate Date = "2026-01-01"
	lastDate  Date = "2030-12-31"
)

func (d Date) valid() bool {
	parsed, err := time.Parse(time.DateOnly, string(d))
	return err == nil && parsed.Format(time.DateOnly) == string(d)
}

func (d Date) check() error {
	if !d.valid() {
		return refuse(InvalidInput, "date")
	}
	if d < firstDate || d > lastDate {
		return refuse(UnsupportedDate, "date")
	}
	return nil
}

func digits(text string, width int) bool {
	if len(text) != width {
		return false
	}
	for i := range len(text) {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}
