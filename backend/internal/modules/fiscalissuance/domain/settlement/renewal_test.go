package settlement

import (
	"slices"
	"testing"
)

// The second renewal has independent subscription, invoice and intent facts.
// The first renewal still has its own signed latest_invoice, even if the
// matching invoice.paid has not been delivered yet.
func threeTerms() []Fact {
	facts := renewal()
	sub, inv, pay := facts[4], facts[5], facts[6]
	from := sub.EndUnix
	sub.EventID, sub.Invoice, sub.StartUnix, sub.EndUnix, sub.CreatedUnix = "s3", "inv3", from, from+28*86400, from+30
	inv.EventID, inv.Invoice, inv.StartUnix, inv.EndUnix, inv.CreatedUnix, inv.PaidUnix = "i3", "inv3", from, sub.EndUnix, from+22, from+20
	pay.EventID, pay.Invoice, pay.PaymentIntent, pay.CreatedUnix = "p3", "inv3", "pi3", from+20
	return append(facts, sub, inv, pay)
}

func TestIntermediateRenewal(t *testing.T) {
	all := threeTerms()
	missing := slices.Delete(slices.Clone(all), 5, 6)
	refund := Fact{Type: "charge.refunded", EventID: "r2", Charge: "ch2", PaymentIntent: "pi2", Amount: price, Refunded: 1, CreatedUnix: end + 300, Valid: true}
	dispute := Fact{Type: "charge.dispute.created", EventID: "d2", Charge: "ch2", Dispute: "dp2", PaymentIntent: "pi2", Status: "needs_response", Disputed: true, Amount: price, CreatedUnix: end + 300, Valid: true}
	won := dispute
	won.Type, won.EventID, won.Status, won.Disputed, won.CreatedUnix = "charge.dispute.closed", "cl2", "won", false, end+310
	unrelated := refund
	unrelated.PaymentIntent = "foreign"
	terminated := all[7]
	terminated.EventID, terminated.Type, terminated.Status = "del", "customer.subscription.deleted", "canceled"
	terminated.CreatedUnix++
	for _, tc := range []struct {
		name  string
		facts []Fact
		want  string
	}{
		{"complete", all, Active},
		{"ended", append(slices.Clone(missing), terminated), Ended},
		{"missing_entire_middle_term", slices.Delete(slices.Clone(all), 4, 7), Review},
		{"missing_invoice_only", missing, Review},
		{"missing_invoice_with_partial_refund", append(slices.Clone(missing), refund), Review},
		{"missing_invoice_with_open_dispute", append(slices.Clone(missing), dispute), Review},
		{"late_invoice", append(slices.Clone(missing), all[5]), Active},
		{"late_invoice_with_partial_refund", append(slices.Clone(missing), refund, all[5]), Review},
		{"late_invoice_with_open_dispute", append(slices.Clone(missing), dispute, all[5]), Review},
		{"complete_with_won_dispute", append(slices.Clone(all), dispute, won), Active},
		{"complete_with_unrelated_refund", append(slices.Clone(all), unrelated), Active},
		{"paid_middle_without_middle_snapshot", slices.Delete(slices.Clone(all), 4, 5), Active},
		{"middle_invoice_missing_payment", slices.Delete(slices.Clone(all), 6, 7), Review},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expectedStart, expectedEnd := int64(0), int64(0)
			if tc.want == Active {
				expectedStart, expectedEnd = all[7].StartUnix, all[7].EndUnix
			}
			facts := slices.Clone(tc.facts)
			for i := range 2 {
				state, from, until := ResolveTerm(all[7].StartUnix+100, issued, ref, plan, price, facts)
				if state != tc.want || from != expectedStart || until != expectedEnd {
					t.Errorf("order %d: got %s [%d,%d), want %s [%d,%d)", i, state, from, until, tc.want, expectedStart, expectedEnd)
				}
				slices.Reverse(facts)
			}
		})
	}
}

// B-BR-FIS-BILL-003. Terms can have different lengths. Require the
// observed boundaries to meet, without estimating a calendar duration.
func TestRenewalBoundaries(t *testing.T) {
	for _, delta := range []int64{-1, 1} {
		facts := threeTerms()
		facts[4].EndUnix += delta
		facts[5].EndUnix += delta
		assertState(t, facts[7].StartUnix+100, Review, facts)
	}
	// An earlier snapshot may also name a different invoice for a
	// different period even if the visible paid chain looks complete.
	facts := threeTerms()
	extra := facts[4]
	extra.StartUnix++
	extra.CreatedUnix++
	extra.EventID, extra.Invoice = "s_extra", "inv_extra"
	assertState(t, facts[7].StartUnix+100, Review, append(facts, extra))
}
