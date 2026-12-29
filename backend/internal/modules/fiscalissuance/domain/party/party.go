// Package party validates one customer or supplier of the company. A valid
// shape never shows that the person, the registration or the address exists
// (B-BR-FIS-230).
package party

import (
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

const MaxRevision int64 = 1<<53 - 1

const (
	Customer = "CUSTOMER"
	Supplier = "SUPPLIER"
	Both     = "BOTH"

	CPF  = "CPF"
	CNPJ = "CNPJ"

	// indIEDest of the goods layout 4.00.
	Contributor    = "1"
	Exempt         = "2"
	NotContributor = "9"
)

// Party is one complete revision. Every field but the role, the indicator and
// the supplier link can identify a person, so no diagnostic may print it.
type Party struct {
	Role              string `json:"role"`
	Name              string `json:"name"`
	Document          string `json:"document"`
	Indicator         string `json:"ie_indicator"`
	StateRegistration string `json:"state_registration"`
	Street            string `json:"street"`
	StreetNumber      string `json:"street_number"`
	Complement        string `json:"complement"`
	District          string `json:"district"`
	PostalCode        string `json:"postal_code"`
	City              string `json:"municipality_code"`
	SupplierID        string `json:"supplier_id"`
}

func (Party) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private party]") }
func (Party) LogValue() slog.Value       { return slog.StringValue("[private party]") }

// The IBGE codes of the 27 states, the first two digits of each city.
var states = strings.Fields("11 12 13 14 15 16 17 21 22 23 24 25 26 27 28 29 31 32 33 35 41 42 43 50 51 52 53")

func (p Party) Valid() bool {
	if !ValidRole(p.Role) || !text(p.Name, 2, 160) || p.Document != "" && DocumentKind(p.Document) == "" ||
		p.SupplierID != "" && !p.Supplies() || p.City != "" && !city(p.City) {
		return false
	}
	switch p.Indicator {
	case Contributor:
		if !registration(p.StateRegistration) {
			return false
		}
	case Exempt:
		if p.StateRegistration != "" {
			return false
		}
	case NotContributor:
		if p.StateRegistration != "" && !registration(p.StateRegistration) {
			return false
		}
	default:
		return false
	}
	if p.Street == "" {
		return p.StreetNumber == "" && p.Complement == "" && p.District == "" && p.PostalCode == ""
	}
	return p.City != "" && text(p.Street, 2, 60) && text(p.StreetNumber, 1, 60) && text(p.District, 2, 60) &&
		(p.Complement == "" || text(p.Complement, 1, 60)) && digits(p.PostalCode, 8) && p.PostalCode != "00000000"
}

func ValidRole(role string) bool { return role == Customer || role == Supplier || role == Both }

func (p Party) Buys() bool     { return p.Role == Customer || p.Role == Both }
func (p Party) Supplies() bool { return p.Role == Supplier || p.Role == Both }

// DocumentKind reads an unformatted CPF or CNPJ with its check digits. The
// CNPJ may be alphanumeric. Anything else has no kind.
func DocumentKind(raw string) string {
	switch len(raw) {
	case 11:
		if cpf(raw) {
			return CPF
		}
	case 14:
		id, err := kernel.ParseCNPJ(raw)
		if err == nil && id.Normalized() == raw && raw != "00000000000000" {
			return CNPJ
		}
	}
	return ""
}

// Mask is the form for lists (B-BR-FIS-235). A CPF keeps its two check digits,
// enough to tell two people with one name apart. A CNPJ names a company.
func Mask(document string) string {
	if DocumentKind(document) == CPF {
		return "***.***.***-" + document[9:]
	}
	return document
}

func cpf(s string) bool {
	if !digits(s, 11) || strings.Count(s, s[:1]) == 11 {
		return false
	}
	for end := 9; end < 11; end++ {
		sum := 0
		for i := range end {
			sum += int(s[i]-'0') * (end + 1 - i)
		}
		if int(s[end]-'0') != sum*10%11%10 {
			return false
		}
	}
	return true
}

func registration(s string) bool { return len(s) >= 2 && len(s) <= 14 && digits(s, len(s)) }

func city(s string) bool { return digits(s, 7) && slices.Contains(states, s[:2]) }

func digits(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func text(s string, least, most int) bool {
	if len(s) > 2*most || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if r > 0xff || !unicode.IsPrint(r) {
			return false
		}
	}
	n := utf8.RuneCountInString(s)
	return n >= least && n <= most
}

// SearchText reports a usable part of a name.
func SearchText(s string) bool { return text(s, 2, 60) }
