// Package dps checks the bounded Sorriso service snapshot for an offline
// rehearsal (B-BR-FIS-NFS-004). It does not issue, sign or reserve numbers.
package dps

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// DomesticB2BSimplified declares federal and municipal assessment inside
// Simples, ordinary taxable service, no withholding and buyer as recipient.
const DomesticB2BSimplified = "DOMESTIC_B2B_SIMPLIFIED"

const sorriso = "5107925"

type private struct{}

func (private) String() string                 { return "DPS(redacted)" }
func (p private) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, p.String()) }
func (p private) LogValue() slog.Value         { return slog.StringValue(p.String()) }
func (p private) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

// Buyer is the identified domestic corporate buyer and recipient.
type Buyer struct {
	private
	CNPJ, Name, City, PostalCode, Street, Number, District string
}

// RTC holds explicitly reviewed cIndOp, CST and cClassTrib for the subset
// with an operation indicator. The caller supplies the related NBS separately.
type RTC struct {
	private
	Operation, CST, Classification string
}

// Snapshot holds facts from a single reviewed service and supplied identity.
// Keep the pointed-to values immutable throughout validation and use.
type Snapshot struct {
	private
	Facts                               review.Facts
	IssuedAt                            time.Time
	Series                              int
	Number                              int64
	GrossCentavos                       int64
	ProviderCNPJ, ProviderIM, IssueCity string
	Description, MunicipalCode, NBS     string
	Buyer                               Buyer
	SimplesBasisPoints                  *int
	Profile                             string
	RTC                                 *RTC
}

const rtcRequiredFrom = "2027-03-01"

// Valid checks local representation and profile consistency only. Registry
// status, a valid tax election and classifications require separate evidence.
func (s Snapshot) Valid() bool {
	return s.Profile == DomesticB2BSimplified && s.service() && s.Buyer.City == sorriso && s.corporateBuyer()
}

// service checks everything but the profile name and who the buyer is.
func (s Snapshot) service() bool {
	// Group 99 requires tribISSQN=4 (restricted Annex I, E0532).
	if !s.Facts.Valid() || s.Facts.Regime != "SIMPLES_ME_EPP" ||
		s.IssueCity != sorriso || s.Facts.ProviderCity != s.IssueCity || s.Facts.ServiceCity != s.IssueCity ||
		strings.HasPrefix(s.Facts.ServiceCode, "99") {
		return false
	}
	_, offset := s.IssuedAt.Zone()
	if s.Facts.Competence < "2026-11-01" || s.IssuedAt.Year() < 2000 || s.IssuedAt.Year() > 2099 ||
		offset != -4*3600 || s.IssuedAt.Nanosecond() != 0 || s.Facts.Competence > s.IssuedAt.Format(time.DateOnly) {
		return false
	}
	if s.Series < 1 || s.Series > 49999 || s.Number < 1 || s.Number > 999_999_999_999_999 ||
		s.GrossCentavos < 1 || s.GrossCentavos > ledger.MaxValueCentavos ||
		s.SimplesBasisPoints == nil || *s.SimplesBasisPoints < 0 || *s.SimplesBasisPoints > 9999 {
		return false
	}
	if !canonicalCNPJ(s.ProviderCNPJ) || !s.Buyer.address() ||
		(s.ProviderIM != "" && !text(s.ProviderIM, 15, false)) ||
		!text(s.Description, 2000, false) || (s.MunicipalCode != "" && !code(s.MunicipalCode, 3)) ||
		(s.NBS != "" && !code(s.NBS, 9)) {
		return false
	}
	// All four codes or none (B-BR-FIS-104). See MissingRTC.
	if s.RTC == nil {
		return s.NBS == "" && s.Facts.Competence < rtcRequiredFrom
	}
	return s.NBS != "" && code(s.RTC.Operation, 6) && code(s.RTC.Classification, 6) &&
		s.RTC.CST == s.RTC.Classification[:3]
}

// MissingRTC names the codes that an incomplete group lacks, in the order of
// the request (B-BR-FIS-104). This profile is Simples outside the regular
// CBS/IBS regime. Joint Act 27/2026, art. 1 §1, starts its duty on 2027-03-01,
// so all four codes may be absent together before that day. The restricted
// Annex I (I367, E0855) still points to earlier dates.
func MissingRTC(competence, nbs, operation, cst, classification string) []string {
	var missing []string
	for _, code := range [...]struct{ name, value string }{
		{"nbs", nbs}, {"operation", operation}, {"cst", cst}, {"classification", classification},
	} {
		if code.value == "" {
			missing = append(missing, code.name)
		}
	}
	if len(missing) == 4 && competence < rtcRequiredFrom {
		return nil
	}
	return missing
}

// ID returns the 45-character infDPS identifier or an empty string. The
// identifier itself is sensitive and must never be logged.
func (s Snapshot) ID() string {
	if !s.Valid() {
		return ""
	}
	return s.identifier()
}

func (s Snapshot) identifier() string {
	return fmt.Sprintf("DPS%s2%s%05d%015d", s.IssueCity, s.ProviderCNPJ, s.Series, s.Number)
}

func (s Snapshot) corporateBuyer() bool {
	return canonicalCNPJ(s.Buyer.CNPJ) && s.Buyer.CNPJ != s.ProviderCNPJ
}

func (b Buyer) address() bool {
	return code(b.City, 7) && code(b.PostalCode, 8) &&
		text(b.Name, 300, false) && text(b.Street, 255, true) && text(b.Number, 60, true) && text(b.District, 60, true)
}

func canonicalCNPJ(v string) bool {
	if len(v) != 14 || v == "00000000000000" {
		return false
	}
	c, err := kernel.ParseCNPJ(v)
	return err == nil && c.Normalized() == v
}

func code(v string, width int) bool {
	if len(v) != width {
		return false
	}
	nonzero := false
	for i := range len(v) {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
		nonzero = nonzero || v[i] != '0'
	}
	return nonzero
}

// The address types derive from restricted TSString (U+0020..U+00FF).
// Keep all text single-line, never silently trim, normalize or escape it.
func text(v string, limit int, latin1 bool) bool {
	if len(v) == 0 || len(v) > utf8.UTFMax*limit || strings.TrimSpace(v) != v {
		return false
	}
	count := 0
	for _, r := range v {
		count++
		if count > limit || (latin1 && r > 0xff) || !unicode.IsPrint(r) || r == utf8.RuneError ||
			r == '\u2800' || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return false
		}
	}
	return true
}
