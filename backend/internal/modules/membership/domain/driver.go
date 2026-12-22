package domain

import (
	"slices"
	"time"
)

// licenceCategories are the categories of the Brazilian licence, in the order
// in which they are stored and shown. None of them implies another here.
var licenceCategories = []string{"A", "ACC", "B", "C", "D", "E"}

const licenceDay = "2006-01-02"

// DriverLicence is all that a driver profile holds (BR-IDN-040): categories
// and the last valid day. There is no licence number, image or remark.
type DriverLicence struct {
	privateValue
	Categories []string
	// ExpiryDay is a calendar day, or empty when nobody informed it.
	ExpiryDay string
}

// DriverEligibility is derived when asked and never stored (BR-IDN-041).
type DriverEligibility string

const (
	DriverEligible    DriverEligibility = "ELIGIBLE"
	DriverExpired     DriverEligibility = "EXPIRED"
	DriverNotInformed DriverEligibility = "NOT_INFORMED"
)

func validLicenceDay(raw string) bool {
	day, err := time.Parse(licenceDay, raw)
	return err == nil && day.Year() >= 1
}

// CanonicalDriverLicence orders the categories and refuses an unknown or a
// repeated one. Both facts are optional.
func CanonicalDriverLicence(v DriverLicence) (DriverLicence, error) {
	if len(v.Categories) > len(licenceCategories) || v.ExpiryDay != "" && !validLicenceDay(v.ExpiryDay) {
		return DriverLicence{}, ErrInvalid
	}
	ordered := make([]string, 0, len(v.Categories))
	for _, known := range licenceCategories {
		if slices.Contains(v.Categories, known) {
			ordered = append(ordered, known)
		}
	}
	if len(ordered) != len(v.Categories) {
		return DriverLicence{}, ErrInvalid
	}
	return DriverLicence{Categories: ordered, ExpiryDay: v.ExpiryDay}, nil
}

// Informed reports whether any licence fact is stated.
func (v DriverLicence) Informed() bool { return len(v.Categories) > 0 || v.ExpiryDay != "" }

// Eligibility answers for one local calendar day. The licence is valid through
// its last day. A fact that is missing is never read as a valid licence.
func (v DriverLicence) Eligibility(day string) (DriverEligibility, error) {
	if _, err := CanonicalDriverLicence(v); err != nil || !validLicenceDay(day) {
		return "", ErrInvalid
	}
	switch {
	case v.ExpiryDay != "" && v.ExpiryDay < day:
		return DriverExpired, nil
	case v.ExpiryDay == "" || len(v.Categories) == 0:
		return DriverNotInformed, nil
	default:
		return DriverEligible, nil
	}
}
