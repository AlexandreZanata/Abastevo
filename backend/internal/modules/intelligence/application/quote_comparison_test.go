package application

import "testing"

func TestQuoteDecisionBindsSupplierLinesValidityAndReason(t *testing.T) {
	offers := []WorkshopOffer{
		{SupplierID: "11223344-1111-4000-8000-000000000001", Parts: "Filter", PartsCents: 2000, Service: "Fitting", LaborCents: 3000, ValidUntil: "2027-06-20", Days: 1, Warranty: 90},
		{SupplierID: "11223344-1111-4000-8000-000000000002", Parts: "Filter and seals", PartsCents: 3000, Service: "Fitting", LaborCents: 3000, ValidUntil: "2027-06-16", Days: 1, Warranty: 180},
		{SupplierID: "11223344-1111-4000-8000-000000000003", Service: "Fitting", LaborCents: 3000, ValidUntil: "2027-06-12", Days: 3, Warranty: 30},
	}
	selected := offers[1]
	price := int64(6000)
	input := SaveWorkOrderInput{Action: "QUOTE", Comparison: &QuoteComparison{Offers: offers}, SupplierID: selected.SupplierID, SelectedQuoteCents: &price, QuoteValidUntil: selected.ValidUntil}
	if input.ValidateComparison("2027-06-09") == nil {
		t.Fatal("missing justification")
	}
	input.Comparison.Reason = "Longer warranty and seals"
	if err := input.ValidateComparison("2027-06-09"); err != nil {
		t.Fatal(err)
	}
	if input.ValidateComparison("2027-06-17") == nil {
		t.Fatal("expired selection")
	}
	price = 5000
	if input.ValidateComparison("2027-06-09") == nil {
		t.Fatal("wrong total")
	}
	price = 6000
	offers[2] = offers[0]
	if input.ValidateComparison("2027-06-09") == nil {
		t.Fatal("repeated bidder")
	}
}
