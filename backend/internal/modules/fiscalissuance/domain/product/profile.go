// Package product validates a company's declared product master data.
// Neither a valid shape nor a GTIN check digit establishes classification,
// ownership, registry status or an applicable tax rule (B-BR-FIS-029).
package product

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxRevision int64 = 1<<53 - 1

// NCMReference is a read-only lookup result, never part of a declaration.
type NCMReference struct {
	Edition string `json:"edition"`
	Listed  bool   `json:"listed"`
}

type Profile struct {
	Description string `json:"description"`
	NCM         string `json:"ncm"`
	Origin      string `json:"origin"`
	GTIN        string `json:"gtin"`
	CEST        string `json:"cest"`
}

func (Profile) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private product]") }
func (Profile) LogValue() slog.Value       { return slog.StringValue("[private product]") }

func (p Profile) Valid() bool {
	if p.Description == "" || len(p.Description) > 240 || strings.TrimSpace(p.Description) != p.Description || utf8.RuneCountInString(p.Description) > 120 {
		return false
	}
	for _, r := range p.Description {
		if r > 0xff || !unicode.IsPrint(r) {
			return false
		}
	}
	return len(p.Origin) == 1 && p.Origin[0] >= '0' && p.Origin[0] <= '8' &&
		len(p.NCM) == 8 && nonzeroDigits(p.NCM) && (p.CEST == "" || len(p.CEST) == 7 && nonzeroDigits(p.CEST)) &&
		(p.GTIN == "SEM GTIN" || validGTIN(p.GTIN))
}

func nonzeroDigits(code string) bool {
	nonzero := false
	for i := range len(code) {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
		nonzero = nonzero || code[i] != '0'
	}
	return nonzero
}

func validGTIN(code string) bool {
	switch len(code) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	if !nonzeroDigits(code) {
		return false
	}
	// Include the check digit with weight one, then alternate 3 and 1
	// from the right. Never parse a barcode as an integer.
	total, weight := 0, 1
	for i := len(code) - 1; i >= 0; i-- {
		total += int(code[i]-'0') * weight
		weight = 4 - weight
	}
	return total%10 == 0
}
