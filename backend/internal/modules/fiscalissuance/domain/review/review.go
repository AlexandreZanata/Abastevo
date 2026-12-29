// Package review compares service draft facts with the Sorriso beta scope.
// Findings are prompts for review and never authorize issuance.
package review

import (
	"errors"
	"log/slog"
	"time"
)

var ErrInvalid = errors.New("fiscal review: invalid facts or day")

type Facts struct {
	Competence   string `json:"competence"`
	Regime       string `json:"regime"`
	ProviderCity string `json:"provider_city"`
	ServiceCity  string `json:"service_city"`
	ServiceCode  string `json:"service_code"`
}

func (Facts) String() string     { return "[private fiscal review]" }
func (f Facts) GoString() string { return f.String() }

func (f Facts) LogValue() slog.Value { return slog.StringValue(f.String()) }

func validDay(day string) bool {
	if len(day) != len(time.DateOnly) {
		return false
	}
	d, err := time.Parse(time.DateOnly, day)
	return err == nil && d.Year() > 0
}

// Check the representation only. Neither registry is consulted here.
func validCode(code string, size int) bool {
	if len(code) != size {
		return false
	}
	nonzero := false
	for i := range len(code) {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
		nonzero = nonzero || code[i] != '0'
	}
	return nonzero
}

func (f Facts) Valid() bool {
	switch f.Regime {
	case "SIMPLES_ME_EPP", "MEI", "OTHER", "UNKNOWN":
		// Only dCompet follows the restricted 1.02 TSData year pattern.
		return validDay(f.Competence) && f.Competence[:2] == "20" &&
			validCode(f.ProviderCity, 7) && validCode(f.ServiceCity, 7) && validCode(f.ServiceCode, 6)
	default:
		return false
	}
}

// Findings uses the server's civil day in America/Cuiaba. Canonical dates
// sort chronologically without converting them to instants.
func (f Facts) Findings(day string) ([]string, error) {
	if !f.Valid() || !validDay(day) {
		return nil, ErrInvalid
	}
	out := make([]string, 0, 7)
	if f.ProviderCity != "5107925" {
		out = append(out, "OUTSIDE_SORRISO")
	}
	if f.ServiceCity != f.ProviderCity {
		out = append(out, "OTHER_SERVICE_CITY")
	}
	if f.Competence > day {
		out = append(out, "FUTURE_COMPETENCE")
	}
	switch f.Regime {
	case "UNKNOWN":
		out = append(out, "REGIME_UNKNOWN")
	case "MEI":
		out = append(out, "MEI_REVIEW")
	case "OTHER":
		out = append(out, "OTHER_REGIME")
	case "SIMPLES_ME_EPP":
		if f.Competence < "2026-11-01" {
			out = append(out, "HISTORICAL_ROUTE")
		}
	}
	if len(out) == 0 {
		out = append(out, "NATIONAL_REVIEW")
	}
	return append(out, "VERIFY_CLASSIFICATION", "VERIFY_TAX_RULES", "VERIFY_CREDENTIALS"), nil
}
