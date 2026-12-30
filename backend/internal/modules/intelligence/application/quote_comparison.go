package application

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// WorkshopOffer records a supplier's actual scope, including omissions. The
// owner may choose a higher bid but its justification survives later reviews.
type WorkshopOffer struct {
	SupplierID string `json:"supplier_id"`
	Parts      string `json:"parts"`
	Service    string `json:"service"`
	PartsCents int64  `json:"parts_cents"`
	LaborCents int64  `json:"labor_cents"`
	Days       int    `json:"days"`
	Warranty   int    `json:"warranty_days"`
	ValidUntil string `json:"valid_until"`
}
type QuoteComparison struct {
	Offers   []WorkshopOffer `json:"offers"`
	Reason   string          `json:"reason"`
	Selected string          `json:"selected,omitempty"`
	Revision int64           `json:"revision,omitempty"`
}

func quoteText(s string) bool {
	return strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= 500 && !strings.ContainsFunc(s, unicode.IsControl)
}
func (o SaveWorkOrderInput) ValidateComparison(today string) error {
	c := o.Comparison
	if c == nil {
		return nil
	}
	if o.Action != "QUOTE" || len(c.Offers) < 2 || len(c.Offers) > 6 || c.Selected != "" || c.Revision != 0 || o.SelectedQuoteCents == nil || !quoteText(c.Reason) || c.Reason == "" {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, q := range c.Offers {
		if _, e := time.Parse(time.DateOnly, q.ValidUntil); e != nil || q.ValidUntil < "0001-01-01" || !canonicalID(q.SupplierID) || seen[q.SupplierID] || q.Days < 0 || q.Days > 3650 || q.Warranty < 0 || q.Warranty > 36500 ||
			q.PartsCents < 0 || q.LaborCents < 0 || q.PartsCents > 1e12 || q.LaborCents > 1e12 || q.PartsCents+q.LaborCents > 1e12 ||
			!quoteText(q.Parts) || !quoteText(q.Service) || q.Parts == "" && q.PartsCents > 0 || q.Service == "" && q.LaborCents > 0 || q.Parts == "" && q.Service == "" {
			return ErrInvalid
		}
		seen[q.SupplierID] = true
		if q.SupplierID == o.SupplierID && (q.ValidUntil < today || q.ValidUntil != o.QuoteValidUntil || q.PartsCents+q.LaborCents != *o.SelectedQuoteCents) {
			return ErrInvalid
		}
	}
	if !seen[o.SupplierID] {
		return ErrInvalid
	}
	return nil
}
