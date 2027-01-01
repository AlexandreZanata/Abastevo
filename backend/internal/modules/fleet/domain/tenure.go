package domain

import (
	"slices"
	"strings"
	"time"
)

// TenureKind says how the organization holds an asset (BR-FLEET-012).
type TenureKind string

const (
	TenureOwned      TenureKind = "OWNED"
	TenureLeased     TenureKind = "LEASED"
	TenureRented     TenureKind = "RENTED"
	TenureThirdParty TenureKind = "THIRD_PARTY"
	TenureLoaned     TenureKind = "LOANED"
)

var tenureKinds = []TenureKind{TenureOwned, TenureLeased, TenureRented, TenureThirdParty, TenureLoaned}

const tenureDay = "2006-01-02"

// Tenure is one stated way of holding an asset. Everything held from others
// names the counterpart; what is owned has none (BR-FLEET-013).
type Tenure struct {
	Kind              TenureKind
	SupplierID        string
	ContractReference string
	// ExpectedEnd is a calendar day, or empty. Reaching it
	// raises one alert and changes nothing else (BR-FLEET-013).
	ExpectedEnd string
}

func ParseTenureKind(raw string) (TenureKind, error) {
	if kind := TenureKind(raw); slices.Contains(tenureKinds, kind) {
		return kind, nil
	}
	return "", ErrInvalid
}

func NewTenure(v Tenure) (Tenure, error) {
	v.ContractReference = strings.TrimSpace(v.ContractReference)
	if _, err := ParseTenureKind(string(v.Kind)); err != nil {
		return Tenure{}, err
	}
	if !validMetadata(v.ContractReference, 80) || (v.Kind == TenureOwned) != (v.SupplierID == "") || v.Kind == TenureOwned && (v.ContractReference != "" || v.ExpectedEnd != "") {
		return Tenure{}, ErrInvalid
	}
	if v.ExpectedEnd != "" {
		if day, err := time.Parse(tenureDay, v.ExpectedEnd); err != nil || day.Year() < 1 {
			return Tenure{}, ErrInvalid
		}
	}
	return v, nil
}

// EndsAfter reports whether the expected end is not before the start's day.
func (v Tenure) EndsAfter(start time.Time) bool {
	return v.ExpectedEnd == "" || v.ExpectedEnd >= start.UTC().Format(tenureDay)
}
