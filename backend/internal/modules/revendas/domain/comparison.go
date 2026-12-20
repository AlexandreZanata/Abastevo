// Package domain validates the narrow, public vehicle data for Revendas.
package domain

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

type Vehicle struct {
	Name       string `json:"name"`
	Fuel       string `json:"fuel"`
	Price      int    `json:"price"`      // Centavos per litre or kWh.
	Efficiency int    `json:"efficiency"` // Hundredths of a km per litre or kWh.
}
type Comparison struct {
	KM    int     `json:"km"`
	Years int     `json:"years"`
	A     Vehicle `json:"a"`
	B     Vehicle `json:"b"`
}
type Draft struct {
	Brand      string     `json:"brand"`
	Comparison Comparison `json:"comparison"`
	Consent    bool       `json:"consent"`
}

var (
	brand      = regexp.MustCompile(`^[\p{L}0-9 &.,'()-]+$`)
	model      = regexp.MustCompile(`^[\p{L}0-9 &.,'()+/:-]+$`)
	meaningful = regexp.MustCompile(`[\p{L}0-9]`)
)

func validName(s string, min, max int, allowed *regexp.Regexp) bool {
	n := utf8.RuneCountInString(s)
	return n >= min && n <= max && strings.TrimSpace(s) == s && !strings.Contains(s, "  ") && allowed.MatchString(s) && meaningful.MatchString(s)
}
func (v Vehicle) valid() bool {
	switch v.Fuel {
	case "gasolina", "etanol", "diesel", "eletrico":
	default:
		return false
	}
	return validName(v.Name, 1, 60, model) && v.Price >= 1 && v.Price <= 9999 && v.Efficiency >= 1 && v.Efficiency <= 30000
}
func (v Draft) Valid() bool {
	c := v.Comparison
	return v.Consent && validName(v.Brand, 2, 50, brand) && c.KM >= 1 && c.KM <= 30000 && c.Years >= 1 && c.Years <= 10 && c.A.valid() && c.B.valid()
}
