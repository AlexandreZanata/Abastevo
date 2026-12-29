package stripehook

import (
	"encoding/json"

	"github.com/stripe/stripe-go/v87"
)

// Amount matching narrows the shared feed. The sink must still match the
// original invoice, exact payment intent and complete checkout binding.
func (h Handler) planForAmount(amount int64) string {
	for plan, o := range h.Offers {
		if o.Amount == amount {
			return plan
		}
	}
	return ""
}

func (h Handler) payment(raw []byte, f *Observation) bool {
	var v stripe.InvoicePayment
	if json.Unmarshal(raw, &v) != nil || v.Object != "invoice_payment" || v.Livemode || v.Currency != "brl" || !v.IsDefault ||
		v.Status != "paid" || v.AmountRequested != v.AmountPaid || f.Invoice == "" || f.PaymentIntent == "" ||
		v.Payment == nil || v.Payment.Type != "payment_intent" {
		return false
	}
	f.Plan = h.planForAmount(v.AmountPaid)
	f.Amount, f.Status = v.AmountPaid, v.Status
	return f.Plan != ""
}

func (h Handler) refund(raw []byte, f *Observation) bool {
	var v stripe.Charge
	if json.Unmarshal(raw, &v) != nil || v.Object != "charge" || v.Livemode || v.Currency != "brl" || f.Charge == "" || f.PaymentIntent == "" ||
		h.planForAmount(v.Amount) == "" || v.AmountRefunded <= 0 || v.AmountRefunded > v.Amount {
		return false
	}
	f.Amount, f.Refunded = v.Amount, v.AmountRefunded
	return true
}

func disputeFact(raw []byte, f *Observation) bool {
	var v stripe.Dispute
	if json.Unmarshal(raw, &v) != nil || v.Object != "dispute" || v.Livemode || v.Currency != "brl" || f.Charge == "" || f.PaymentIntent == "" || f.Dispute == "" || v.Amount <= 0 {
		return false
	}
	closed := f.Type == "charge.dispute.closed"
	switch v.Status {
	case "warning_closed", "won", "lost":
		if !closed {
			return false
		}
	case "warning_needs_response", "warning_under_review", "needs_response", "under_review", "prevented":
		if closed {
			return false
		}
	default:
		return false
	}
	f.Amount, f.Status = v.Amount, string(v.Status)
	f.Disputed = !(closed && (v.Status == "won" || v.Status == "warning_closed"))
	return true
}
