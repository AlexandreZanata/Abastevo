package application

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// SurveySeller is what one sheet of the weekly ANP survey says about a seller.
// The municipality and the state are empty when the sheet names no known city.
type SurveySeller struct {
	CNPJ             string
	LegalName        string
	TradeName        string
	MunicipalityCode string
	State            string
}

// surveyCPF is a CPF in two forms that the sheets have and the shared rule of
// kernel does not: with only the last separator, or with a digit lost.
var surveyCPF = regexp.MustCompile(`(^|[^0-9A-Za-z])(?:[0-9]{9}-[0-9]{2}|[0-9]{10})([^0-9A-Za-z]|$)`)

// Name is the display name of the seller without any CPF, or empty when the
// sheet has none (B-BR-STATION-SURVEY-01 and 02).
func (s SurveySeller) Name() string {
	return domain.StationDisplayName(surveyName(s.LegalName), surveyName(s.TradeName), s.CNPJ, "")
}

// surveyName is one name cell without any CPF. A cell without a letter, as "999",
// names nobody.
func surveyName(cell string) string {
	for surveyCPF.MatchString(cell) {
		cell = surveyCPF.ReplaceAllString(cell, "$1$2")
	}
	if !strings.ContainsFunc(cell, unicode.IsLetter) {
		return ""
	}
	return kernel.PublicStationLegalName(cell)
}
