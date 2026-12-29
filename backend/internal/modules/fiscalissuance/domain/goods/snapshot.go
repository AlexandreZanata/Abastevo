// Package goods validates one restricted domestic resale rehearsal.
// It does not authorize a sale, infer tax rules or reserve a number.
package goods

import (
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

const Scenario = "SIMPLES_RESALE_CASH_2026"

type private struct{}

func (private) String() string               { return "[private goods rehearsal]" }
func (p private) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, p.String()) }
func (p private) LogValue() slog.Value       { return slog.StringValue(p.String()) }
func (private) MarshalJSON() ([]byte, error) { return []byte(`"[private goods rehearsal]"`), nil }

type Address struct {
	private
	Street, Number, District, PostalCode string
}

type Snapshot struct {
	private
	Scenario, Model, NumericCode                string
	IssuedAt                                    time.Time
	Series, Number                              int
	IssuerName, IssuerCNPJ, IssuerIE, BuyerCNPJ string
	IssuerAddress, BuyerAddress                 Address
	SKU, Unit                                   string
	QuantityMilli, AmountCentavos               int64
	Profile                                     product.Profile
}

var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_.-]{0,39}$`)

func text(s string, minChars int) bool {
	if len(s) > 120 || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if r > 0xff || !unicode.IsPrint(r) {
			return false
		}
	}
	count := utf8.RuneCountInString(s)
	return count >= minChars && count <= 60
}

func digits(s string, n int) bool {
	if len(s) != n {
		return false
	}
	nonzero := false
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		nonzero = nonzero || s[i] != '0'
	}
	return nonzero
}

func (a Address) valid() bool {
	return digits(a.PostalCode, 8) && text(a.Street, 2) && text(a.Number, 1) && text(a.District, 2)
}

func cnpj(s string) bool {
	if len(s) != 14 || s == "00000000000000" {
		return false
	}
	id, err := kernel.ParseCNPJ(s)
	return err == nil && id.Normalized() == s
}

func validCode(s string, number int) bool {
	// Also exclude the known B03-10 model 55 patterns for 65 in this rehearsal.
	if !digits(s, 8) || strings.Contains("01234567890123456", s) || strings.Count(s, s[:1]) == 8 {
		return false
	}
	value, err := strconv.Atoi(s)
	return err == nil && value != number
}

func (s Snapshot) Valid() bool {
	_, offset := s.IssuedAt.Zone()
	if s.Scenario != Scenario || s.IssuedAt.Year() != 2026 || offset != -4*3600 || s.IssuedAt.Nanosecond() != 0 ||
		s.Series < 1 || s.Series > 889 || s.Number < 1 || s.Number > 999999999 || !validCode(s.NumericCode, s.Number) ||
		!text(s.IssuerName, 2) || !cnpj(s.IssuerCNPJ) || !digits(s.IssuerIE, 9) || !s.IssuerAddress.valid() {
		return false
	}
	if !skuPattern.MatchString(s.SKU) || !(s.Unit == "UN" || s.Unit == "KG" || s.Unit == "L" || s.Unit == "M") ||
		!s.Profile.Valid() || s.Profile.Origin != "0" || s.Profile.CEST != "" || strings.HasPrefix(s.Profile.NCM, "27") || s.UnitPrice() == "" {
		return false
	}
	switch s.Model {
	case "55":
		return cnpj(s.BuyerCNPJ) && s.BuyerCNPJ != s.IssuerCNPJ && s.BuyerAddress.valid()
	case "65":
		return s.BuyerCNPJ == "" && s.BuyerAddress == (Address{}) && s.AmountCentavos < 1_000_000
	default:
		return false
	}
}

// UnitPrice returns a BRL decimal rounded once to 10 places (I10a/I14a).
// Keep the integral part separate. Multiplying the unsplit numerator
// by 10^10 would overflow. The remainder is less than 10^9, so the
// half-up numerator fits uint64. Even at the maximum quantity the line
// rounding error is at most BRL 0.00005, preserving the original centavo.
func (s Snapshot) UnitPrice() string {
	if s.QuantityMilli <= 0 || s.QuantityMilli > ledger.MaxQuantityMilli || s.AmountCentavos <= 0 || s.AmountCentavos > ledger.MaxValueCentavos {
		return ""
	}
	n, q := uint64(10*s.AmountCentavos), uint64(s.QuantityMilli)
	whole, rem := n/q, n%q
	if whole >= 100_000_000_000 {
		return ""
	}
	frac := (rem*10_000_000_000 + q/2) / q
	return fmt.Sprintf("%d.%010d", whole, frac)
}

// AccessKey builds the simulated key from the local civil month. The
// check digit confirms shape only (MOC 2.2.6.2, joint NT 2025.001).
func (s Snapshot) AccessKey() string {
	if !s.Valid() {
		return ""
	}
	body := fmt.Sprintf("51%s%s%s%03d%09d1%s", s.IssuedAt.Format("0601"), s.IssuerCNPJ, s.Model, s.Series, s.Number, s.NumericCode)
	sum := 0
	for i := range len(body) {
		sum += int(body[42-i]-'0') * (2 + i%8)
	}
	dv := 11 - sum%11
	if dv >= 10 {
		dv = 0
	}
	return body + strconv.Itoa(dv)
}
