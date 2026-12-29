package stripehook

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/stripe/stripe-go/v87"
)

// Extract only opaque references before full decoding. A malformed signed
// amount or period still leaves a usable correlation for private review.
type object map[string]any

func (m object) child(key string) object {
	v, _ := m[key].(map[string]any)
	return v
}

func (m object) id(key, prefix string) string {
	v, ok := m[key].(string)
	if !ok {
		expanded := m.child(key)
		if expanded["livemode"] == true {
			return ""
		}
		v, _ = expanded["id"].(string)
	}
	if !ref(v, prefix) {
		return ""
	}
	return v
}

func (m object) scoped() bool {
	meta := m.child("metadata")
	return meta["app"] == "abastevo" && meta["abastevo_billing_scope"] == "fiscal"
}

func (m object) foreign() bool {
	meta := m.child("metadata")
	return meta["app"] != nil && meta["app"] != "abastevo" || meta["abastevo_billing_scope"] != nil && meta["abastevo_billing_scope"] != "fiscal"
}

func (h Handler) observe(event stripe.Event) (Observation, bool) {
	f := Observation{Type: string(event.Type), EventID: event.ID, CreatedUnix: event.Created}
	m := object(event.Data.Object)
	raw := event.Data.Raw
	scoped := m.scoped()
	switch event.Type {
	case "checkout.session.completed":
		if !scoped {
			return Observation{}, false
		}
		f.Session = m.id("id", "cs_test_")
		f.PaymentLink = m.id("payment_link", "plink_")
		f.Subscription = m.id("subscription", "sub_")
		f.Customer = m.id("customer", "cus_")
		f.Invoice = m.id("invoice", "in_")
		if v, ok := m["client_reference_id"].(string); ok && reference.MatchString(v) {
			f.ClientReference = v
		}
		// An expanded link may supply its own metadata. Contradictory
		// evidence belongs in review under the signed session's scope.
		f.Valid = !m.child("payment_link").foreign() && h.checkout(raw, &f)
	case "checkout.session.expired":
		if !scoped {
			return Observation{}, false
		}
		f.Session = m.id("id", "cs_test_")
		f.PaymentLink = m.id("payment_link", "plink_")
		if v, ok := m["client_reference_id"].(string); ok && reference.MatchString(v) {
			f.ClientReference = v
		}
		f.Valid = !m.child("payment_link").foreign() && h.expired(raw, m, &f)
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		if !scoped {
			return Observation{}, false
		}
		f.Subscription = m.id("id", "sub_")
		f.Customer = m.id("customer", "cus_")
		f.Invoice = m.id("latest_invoice", "in_")
		f.Valid = h.subscription(raw, &f)
	case "invoice.paid", "invoice.payment_failed":
		details := m.child("parent").child("subscription_details")
		scoped = details.scoped()
		if !scoped || m.foreign() {
			return Observation{}, false
		}
		f.Subscription = details.id("subscription", "sub_")
		f.Customer = m.id("customer", "cus_")
		f.Invoice = m.id("id", "in_")
		f.Valid = h.invoice(raw, &f)
	case "invoice_payment.paid":
		if m.foreign() {
			return Observation{}, false
		}
		f.Invoice = m.id("invoice", "in_")
		f.PaymentIntent = m.child("payment").id("payment_intent", "pi_")
		f.Valid = h.payment(raw, &f)
	case "charge.refunded":
		if m.foreign() {
			return Observation{}, false
		}
		f.Charge = m.id("id", "ch_")
		f.PaymentIntent = m.id("payment_intent", "pi_")
		f.Valid = h.refund(raw, &f)
	case "charge.dispute.created", "charge.dispute.closed":
		if m.foreign() {
			return Observation{}, false
		}
		f.Charge = m.id("charge", "ch_")
		f.PaymentIntent = m.id("payment_intent", "pi_")
		f.Dispute = m.id("id", "dp_")
		f.Valid = disputeFact(raw, &f)
	default:
		return Observation{}, false
	}
	// Discard unrelated merchant traffic. Only a scoped malformed event
	// can generate an invalid fact for quarantine. Retain its IDs alone.
	if !f.Valid {
		if !scoped {
			return Observation{}, false
		}
		f.Plan, f.Status = "", ""
		f.StartUnix, f.EndUnix, f.PaidUnix, f.Amount, f.Refunded = 0, 0, 0, 0, 0
		f.Cancelling, f.Initial, f.Disputed = false, false, false
	}
	return f, f.PaymentLink != "" || f.Subscription != "" || f.Invoice != "" || f.PaymentIntent != ""
}

func (h Handler) checkout(raw []byte, f *Observation) bool {
	var v stripe.CheckoutSession
	if json.Unmarshal(raw, &v) != nil || v.Object != "checkout.session" || v.Livemode || v.Mode != "subscription" || v.Status != "complete" || v.PaymentStatus != "paid" ||
		v.Currency != "brl" || v.PaymentLink == nil || v.PaymentLink.Livemode || len(v.PaymentMethodTypes) != 1 || v.PaymentMethodTypes[0] != "card" ||
		v.PaymentLink.Object != "" && v.PaymentLink.Object != "payment_link" ||
		v.AllowPromotionCodes || len(v.Discounts) != 0 || v.AutomaticTax != nil && v.AutomaticTax.Enabled ||
		f.PaymentLink == "" || v.PaymentLink.ID != f.PaymentLink || f.ClientReference == "" || v.ClientReferenceID != f.ClientReference ||
		f.Session == "" || f.Customer == "" || f.Subscription == "" || f.Invoice == "" {
		return false
	}
	return h.slot(&v, f)
}

// expired is proof that one unpaid session of an approved link can no longer
// complete (B-BR-FIS-110). A session that can be recovered, or that names a
// subscription, invoice or payment, proves nothing.
func (h Handler) expired(raw []byte, m object, f *Observation) bool {
	var v stripe.CheckoutSession
	if json.Unmarshal(raw, &v) != nil || v.Object != "checkout.session" || v.Livemode || v.Mode != "subscription" || v.Status != "expired" ||
		v.PaymentStatus != "unpaid" || v.Currency != "brl" || v.PaymentLink == nil || v.PaymentLink.Livemode ||
		v.PaymentLink.Object != "" && v.PaymentLink.Object != "payment_link" || v.AfterExpiration != nil && v.AfterExpiration.Recovery != nil ||
		m["subscription"] != nil || m["invoice"] != nil || m["payment_intent"] != nil ||
		f.PaymentLink == "" || v.PaymentLink.ID != f.PaymentLink || f.ClientReference == "" || v.ClientReferenceID != f.ClientReference || f.Session == "" {
		return false
	}
	return h.slot(&v, f)
}

// slot matches the approved plan by its exact link, amount and signed policy.
func (h Handler) slot(v *stripe.CheckoutSession, f *Observation) bool {
	for plan, o := range h.Offers {
		if o.Amount != v.AmountTotal {
			continue
		}
		slot := 1
		if o.LinkID != f.PaymentLink {
			pos := slices.Index(o.ExtraLinkIDs, f.PaymentLink)
			if pos < 0 {
				continue
			}
			slot = pos + 2
		}
		if h.RequireSingleUse && (v.Metadata["abastevo_fiscal_link_policy"] != "single_use_v1" ||
			v.Metadata["abastevo_fiscal_slot"] != fmt.Sprintf("%s_%02d", strings.ToLower(plan), slot)) {
			return false
		}
		f.Plan, f.Amount, f.Status = plan, o.Amount, string(v.Status)
		return true
	}
	return false
}

func (h Handler) price(id string, amount int64) string {
	for plan, o := range h.Offers {
		if o.PriceID == id && o.Amount == amount {
			return plan
		}
	}
	return ""
}

func period(start, end int64) bool { return start > 0 && end > start && end-start <= 32*86400 }

func (h Handler) subscription(raw []byte, f *Observation) bool {
	var v stripe.Subscription
	if json.Unmarshal(raw, &v) != nil || v.Object != "subscription" || v.Livemode || f.Subscription == "" || f.Customer == "" ||
		v.Currency != "brl" || v.CollectionMethod != "charge_automatically" || v.Items == nil || v.Items.HasMore || len(v.Items.Data) != 1 ||
		v.TrialEnd != 0 || v.PauseCollection != nil || len(v.Discounts) != 0 || v.LatestInvoice != nil && f.Invoice == "" {
		return false
	}
	item := v.Items.Data[0]
	if item == nil || item.Quantity != 1 || item.Subscription != f.Subscription || len(item.Discounts) != 0 || !period(item.CurrentPeriodStart, item.CurrentPeriodEnd) ||
		item.Price == nil || item.Price.Livemode || item.Price.Currency != "brl" || item.Price.Recurring == nil || item.Price.Recurring.Interval != "month" ||
		item.Price.Recurring.IntervalCount != 1 || item.Price.Recurring.UsageType != "licensed" {
		return false
	}
	f.Plan = h.price(item.Price.ID, item.Price.UnitAmount)
	if f.Plan == "" {
		return false
	}
	switch v.Status {
	case "active", "past_due", "paused", "unpaid", "incomplete", "canceled", "incomplete_expired":
		f.Status = string(v.Status)
	default:
		return false
	}
	f.Cancelling = v.CancelAtPeriodEnd || v.CancelAt != 0
	f.Amount, f.StartUnix, f.EndUnix = item.Price.UnitAmount, item.CurrentPeriodStart, item.CurrentPeriodEnd
	return f.Type != "customer.subscription.deleted" || v.Status == "canceled" || v.Status == "incomplete_expired"
}

func (h Handler) invoice(raw []byte, f *Observation) bool {
	var v stripe.Invoice
	if json.Unmarshal(raw, &v) != nil || v.Object != "invoice" || v.Livemode || f.Subscription == "" || f.Customer == "" || f.Invoice == "" ||
		v.Parent == nil || v.Parent.Type != "subscription_details" || v.Currency != "brl" || v.CollectionMethod != "charge_automatically" ||
		v.BillingReason != "subscription_create" && v.BillingReason != "subscription_cycle" || v.Lines == nil || v.Lines.HasMore || len(v.Lines.Data) != 1 {
		return false
	}
	line := v.Lines.Data[0]
	if line == nil || line.Currency != "brl" || line.Quantity != 1 || line.Amount != v.AmountDue ||
		line.Pricing == nil || line.Pricing.Type != "price_details" || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil ||
		line.Parent == nil || line.Parent.Type != "subscription_item_details" || line.Parent.SubscriptionItemDetails == nil ||
		line.Parent.SubscriptionItemDetails.Proration || line.Parent.SubscriptionItemDetails.Subscription != f.Subscription ||
		line.Period == nil || !period(line.Period.Start, line.Period.End) {
		return false
	}
	f.Plan = h.price(line.Pricing.PriceDetails.Price.ID, v.AmountDue)
	if f.Plan == "" || v.AmountPaidOffStripe != 0 {
		return false
	}
	f.Initial = v.BillingReason == "subscription_create"
	f.Amount, f.StartUnix, f.EndUnix = v.AmountDue, line.Period.Start, line.Period.End
	if f.Type == "invoice.payment_failed" {
		if v.Status != "open" || v.AmountRemaining != v.AmountDue || v.AmountPaid != 0 {
			return false
		}
		f.Status = string(v.Status)
		return true
	}
	if v.Status != "paid" || v.AmountPaid != v.AmountDue || v.AmountRemaining != 0 || v.StatusTransitions == nil || v.StatusTransitions.PaidAt <= 0 {
		return false
	}
	f.Status, f.PaidUnix = string(v.Status), v.StatusTransitions.PaidAt
	return true
}
