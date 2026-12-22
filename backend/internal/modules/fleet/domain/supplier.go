package domain

import (
	"slices"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// SupplierKind says what the organization buys from a supplier.
type SupplierKind string

const (
	SupplierStation  SupplierKind = "STATION"
	SupplierWorkshop SupplierKind = "WORKSHOP"
	SupplierLessor   SupplierKind = "LESSOR"
	SupplierParts    SupplierKind = "PARTS"
	SupplierInsurer  SupplierKind = "INSURER"
	SupplierOther    SupplierKind = "OTHER"
)

var supplierKinds = []SupplierKind{SupplierStation, SupplierWorkshop, SupplierLessor, SupplierParts, SupplierInsurer, SupplierOther}

var federativeUnits = strings.Fields("AC AL AM AP BA CE DF ES GO MA MG MS MT PA PB PE PI PR RJ RN RO RR RS SC SE SP TO")

const (
	CNPJDocument = "CNPJ"
	CPFDocument  = "CPF"
)

// Supplier is the editable content of one supplier (BR-FLEET-034/035).
type Supplier struct {
	Kinds                        []SupplierKind
	Name, LegalName              string
	DocumentKind, Document       string
	Municipality, State, Contact string
	// StationID names a catalog station and gives no right over it.
	StationID string
}

func ParseSupplierKind(raw string) (SupplierKind, error) {
	if kind := SupplierKind(raw); slices.Contains(supplierKinds, kind) {
		return kind, nil
	}
	return "", ErrInvalid
}

// NewSupplier trims the text, orders the kinds and normalizes the document.
// The kind of the document follows its length: 14 characters or 11 digits.
func NewSupplier(v Supplier) (Supplier, error) {
	out := Supplier{Name: strings.TrimSpace(v.Name), LegalName: strings.TrimSpace(v.LegalName), Municipality: strings.TrimSpace(v.Municipality), Contact: strings.TrimSpace(v.Contact), State: v.State, StationID: v.StationID}
	for _, kind := range supplierKinds {
		if slices.Contains(v.Kinds, kind) {
			out.Kinds = append(out.Kinds, kind)
		}
	}
	if len(out.Kinds) == 0 || len(out.Kinds) != len(v.Kinds) || out.Name == "" || !validMetadata(out.Name, 120) || !validMetadata(out.LegalName, 160) || !validMetadata(out.Municipality, 120) || !validMetadata(out.Contact, 160) {
		return Supplier{}, ErrInvalid
	}
	if out.State != "" && !slices.Contains(federativeUnits, out.State) || out.StationID != "" && out.Kinds[0] != SupplierStation {
		return Supplier{}, ErrInvalid
	}
	if v.Document != "" {
		var err error
		if out.DocumentKind, out.Document, err = SupplierDocument(v.Document); err != nil {
			return Supplier{}, err
		}
	}
	if v.DocumentKind != "" && v.DocumentKind != out.DocumentKind {
		return Supplier{}, ErrInvalid
	}
	return out, nil
}

// SupplierDocument reads a CNPJ or a CPF with its check digits.
func SupplierDocument(raw string) (kind, normalized string, err error) {
	if cnpj, err := kernel.ParseCNPJ(raw); err == nil {
		return CNPJDocument, cnpj.Normalized(), nil
	}
	digits := make([]byte, 0, 11)
	for i := range len(raw) {
		switch c := raw[i]; {
		case c >= '0' && c <= '9':
			digits = append(digits, c)
		case c == '.' || c == '-' || c == ' ':
		default:
			return "", "", ErrInvalid
		}
	}
	if len(digits) != 11 || strings.Count(string(digits), string(digits[:1])) == 11 || cpfDigit(digits[:9]) != digits[9] || cpfDigit(digits[:10]) != digits[10] {
		return "", "", ErrInvalid
	}
	return CPFDocument, string(digits), nil
}

func cpfDigit(digits []byte) byte {
	sum := 0
	for i, c := range digits {
		sum += int(c-'0') * (len(digits) + 1 - i)
	}
	if rest := sum % 11; rest >= 2 {
		return byte('0' + 11 - rest)
	}
	return '0'
}
