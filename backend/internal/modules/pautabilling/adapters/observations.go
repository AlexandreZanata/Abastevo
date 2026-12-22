package adapters

import (
	"context"
	"encoding/json"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/pautabilling"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautabilling/domain"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stripe/stripe-go/v87"
)

// The merchant is shared. A generic app tag alone must not accept a
// personal Premium, company or other service's subscription.
func ours(m map[string]string) bool {
	return m["app"] == "abastevo" && m["abastevo_billing_scope"] == "pauta"
}

func instant(unix int64) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: time.Unix(unix, 0).UTC(), Valid: true}
}

// Only the two types of unscoped observations (invoice payments and
// adjustments) can be staged without Pauta metadata. They are inert until
// joined to the exact signed invoice of a bound subscription.
func (s *Service) observe(e stripe.Event) (observation, error) {
	switch e.Type {
	case "checkout.session.completed":
		var v stripe.CheckoutSession
		if json.Unmarshal(e.Data.Raw, &v) != nil {
			return nil, ErrConflict
		}
		return s.completion(e, v)
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		var v stripe.Subscription
		if json.Unmarshal(e.Data.Raw, &v) != nil {
			return nil, ErrConflict
		}
		return s.subscription(e, v)
	case "invoice.paid", "invoice.payment_failed":
		var v stripe.Invoice
		if json.Unmarshal(e.Data.Raw, &v) != nil {
			return nil, ErrConflict
		}
		return s.invoice(e, v)
	case "invoice_payment.paid":
		var v stripe.InvoicePayment
		if json.Unmarshal(e.Data.Raw, &v) != nil {
			return nil, ErrConflict
		}
		return s.payment(v)
	case "charge.refunded":
		var v stripe.Charge
		if json.Unmarshal(e.Data.Raw, &v) != nil {
			return nil, ErrConflict
		}
		if v.Object != "charge" || v.Livemode != s.cfg.Live || v.Currency != "brl" || v.Amount != domain.Price ||
			v.PaymentIntent == nil || !ref(v.PaymentIntent.ID, "pi_") || v.AmountRefunded <= 0 || v.AmountRefunded > domain.Price {
			return nil, nil
		}
		return adjustment(db.RecordAdjustmentParams{IntentDigest: s.digest(v.PaymentIntent.ID), Refunded: v.AmountRefunded}), nil
	case "charge.dispute.created", "charge.dispute.closed":
		var v stripe.Dispute
		if json.Unmarshal(e.Data.Raw, &v) != nil {
			return nil, ErrConflict
		}
		if v.Object != "dispute" || v.Livemode != s.cfg.Live || v.Currency != "brl" || v.PaymentIntent == nil || !ref(v.PaymentIntent.ID, "pi_") {
			return nil, nil
		}
		closed := e.Type == "charge.dispute.closed"
		won := closed && (v.Status == "won" || v.Status == "warning_closed")
		return adjustment(db.RecordAdjustmentParams{IntentDigest: s.digest(v.PaymentIntent.ID), Disputed: !won, DisputeObserved: e.Created, DisputeClosed: closed}), nil
	default:
		return nil, nil
	}
}

func adjustment(v db.RecordAdjustmentParams) observation {
	return func(ctx context.Context, q *db.Queries) ([]byte, error) {
		if err := q.RecordAdjustment(ctx, v); err != nil {
			return nil, err
		}
		return byIntent(ctx, q, v.IntentDigest)
	}
}

func (s *Service) completion(e stripe.Event, v stripe.CheckoutSession) (observation, error) {
	if !ours(v.Metadata) {
		return nil, nil
	}
	if v.Object != "checkout.session" || v.Livemode != s.cfg.Live || v.Status != "complete" ||
		v.PaymentStatus != "paid" || v.Mode != "subscription" || v.Currency != "brl" || v.AmountTotal != domain.Price ||
		v.PaymentLink == nil || v.PaymentLink.ID != s.cfg.PaymentLinkID || !ref(v.ID, "cs_") ||
		v.Customer == nil || !ref(v.Customer.ID, "cus_") || v.Subscription == nil || !ref(v.Subscription.ID, "sub_") ||
		v.Invoice == nil || !ref(v.Invoice.ID, "in_") || len(v.PaymentMethodTypes) != 1 || v.PaymentMethodTypes[0] != "card" {
		return nil, ErrConflict
	}
	id, invalid := checkoutReference(v.ClientReferenceID)
	p := db.LinkCheckoutParams{
		SessionDigest: s.digest(v.ID), CustomerDigest: s.digest(v.Customer.ID), SubscriptionDigest: s.digest(v.Subscription.ID),
		InitialInvoiceDigest: s.digest(v.Invoice.ID), ID: id, Live: v.Livemode, Price: s.cfg.PriceID, PaymentLink: v.PaymentLink.ID,
	}
	issue := db.RecordLinkExceptionParams{
		Live: p.Live, SessionDigest: p.SessionDigest, CustomerDigest: p.CustomerDigest,
		SubscriptionDigest: p.SubscriptionDigest, InvoiceDigest: p.InitialInvoiceDigest,
		EventDigest: s.digest(e.ID), OccurredAt: instant(e.Created),
	}
	return func(ctx context.Context, q *db.Queries) ([]byte, error) {
		b, err := q.LinkBinding(ctx, db.LinkBindingParams{CheckoutID: id, SessionDigest: p.SessionDigest,
			CustomerDigest: p.CustomerDigest, SubscriptionDigest: p.SubscriptionDigest, InvoiceDigest: p.InitialInvoiceDigest})
		if err != nil {
			return nil, err
		}
		switch {
		case b.Same:
			return nil, nil
		case b.Flagged:
			// Even a second valid signature cannot reassign a quarantined payment.
			return nil, ErrConflict
		case b.Protected:
			issue.Reason = "PROTECTED_BINDING"
		case invalid != nil:
			issue.Reason = "MISSING_REFERENCE"
		case b.Taken:
			issue.Reason = "DUPLICATE_PURCHASE"
		default:
			n, err := q.LinkCheckout(ctx, p)
			if err != nil {
				return nil, err
			}
			if n == 1 {
				return p.SubscriptionDigest, nil
			}
			issue.Reason = "UNBOUND_REFERENCE"
		}
		if err := q.RecordLinkException(ctx, issue); err != nil {
			return nil, err
		}
		return nil, errReview
	}, nil
}

func (s *Service) subscription(e stripe.Event, v stripe.Subscription) (observation, error) {
	if !ours(v.Metadata) {
		return nil, nil
	}
	if v.Object != "subscription" || v.Livemode != s.cfg.Live || !ref(v.ID, "sub_") ||
		v.Customer == nil || !ref(v.Customer.ID, "cus_") || v.Currency != "brl" || v.CollectionMethod != "charge_automatically" ||
		v.Items == nil || v.Items.HasMore || len(v.Items.Data) != 1 {
		return nil, ErrConflict
	}
	item := v.Items.Data[0]
	if item == nil || item.Quantity != 1 || item.Price == nil || item.Price.ID != s.cfg.PriceID ||
		item.Price.UnitAmount != domain.Price || item.Price.Currency != "brl" || item.Price.Recurring == nil ||
		item.Price.Recurring.Interval != "month" || item.Price.Recurring.IntervalCount != 1 || item.Price.Recurring.UsageType != "licensed" {
		return nil, ErrConflict
	}
	p := db.RecordContractParams{SubscriptionDigest: s.digest(v.ID), CustomerDigest: s.digest(v.Customer.ID),
		Price: item.Price.ID, Observed: e.Created, Cancelling: v.CancelAtPeriodEnd || v.CancelAt != 0}
	switch v.Status {
	case "active":
		p.State = "active"
		p.Precedence = 10
	case "past_due", "paused", "unpaid":
		p.State = "past_due"
		p.Precedence = 20
	case "canceled", "incomplete_expired":
		p.State = "cancelled"
		p.Precedence = 30
		p.Cancelling = false
	case "incomplete":
		p.State = "processing"
	default:
		return nil, ErrConflict
	}
	if e.Type == "customer.subscription.deleted" && p.State != "cancelled" {
		return nil, ErrConflict
	}
	if p.Cancelling {
		p.Precedence++
	}
	return contract(p), nil
}

func contract(p db.RecordContractParams) observation {
	return func(ctx context.Context, q *db.Queries) ([]byte, error) {
		return p.SubscriptionDigest, q.RecordContract(ctx, p)
	}
}

func (s *Service) invoice(e stripe.Event, v stripe.Invoice) (observation, error) {
	if v.Parent == nil || v.Parent.SubscriptionDetails == nil || !ours(v.Parent.SubscriptionDetails.Metadata) {
		return nil, nil
	}
	sub := v.Parent.SubscriptionDetails.Subscription
	if v.Object != "invoice" || v.Livemode != s.cfg.Live || !ref(v.ID, "in_") || sub == nil || !ref(sub.ID, "sub_") ||
		v.Parent.Type != "subscription_details" || v.Customer == nil || !ref(v.Customer.ID, "cus_") ||
		v.Currency != "brl" || v.AmountDue != domain.Price || v.CollectionMethod != "charge_automatically" ||
		(v.BillingReason != "subscription_create" && v.BillingReason != "subscription_cycle") ||
		v.Lines == nil || v.Lines.HasMore || len(v.Lines.Data) != 1 {
		return nil, ErrConflict
	}
	line := v.Lines.Data[0]
	if line == nil || line.Currency != "brl" || line.Amount != domain.Price || line.Quantity != 1 ||
		line.Pricing == nil || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil || line.Pricing.PriceDetails.Price.ID != s.cfg.PriceID ||
		line.Parent == nil || line.Parent.Type != "subscription_item_details" || line.Parent.SubscriptionItemDetails == nil ||
		line.Parent.SubscriptionItemDetails.Proration || line.Parent.SubscriptionItemDetails.Subscription != sub.ID ||
		line.Period == nil || line.Period.Start <= 0 || line.Period.End <= line.Period.Start || line.Period.End-line.Period.Start > 32*86400 {
		return nil, ErrConflict
	}
	if e.Type == "invoice.payment_failed" {
		p := db.MarkCollectionFailureParams{SubscriptionDigest: s.digest(sub.ID), CustomerDigest: s.digest(v.Customer.ID), Price: s.cfg.PriceID, Observed: e.Created}
		return func(ctx context.Context, q *db.Queries) ([]byte, error) {
			return nil, q.MarkCollectionFailure(ctx, p)
		}, nil
	}
	if v.Status != "paid" || v.AmountPaid != domain.Price || v.AmountRemaining != 0 || v.AmountPaidOffStripe != 0 ||
		v.StatusTransitions == nil || v.StatusTransitions.PaidAt <= 0 {
		return nil, ErrConflict
	}
	p := db.RecordInvoiceParams{Invoice: v.ID, InvoiceDigest: s.digest(v.ID), SubscriptionDigest: s.digest(sub.ID),
		CustomerDigest: s.digest(v.Customer.ID), Price: s.cfg.PriceID, Initial: v.BillingReason == "subscription_create",
		StartsAt: instant(line.Period.Start), EndsAt: instant(line.Period.End), PaidAt: instant(v.StatusTransitions.PaidAt)}
	return func(ctx context.Context, q *db.Queries) ([]byte, error) {
		return p.SubscriptionDigest, q.RecordInvoice(ctx, p)
	}, nil
}

func (s *Service) payment(v stripe.InvoicePayment) (observation, error) {
	if v.Object != "invoice_payment" || v.Livemode != s.cfg.Live || v.AmountPaid != domain.Price ||
		v.Currency != "brl" || !v.IsDefault || v.Status != "paid" || v.Invoice == nil || !ref(v.Invoice.ID, "in_") ||
		v.Payment == nil || v.Payment.Type != "payment_intent" || v.Payment.PaymentIntent == nil || !ref(v.Payment.PaymentIntent.ID, "pi_") {
		return nil, nil
	}
	p := db.RecordIntentParams{IntentDigest: s.digest(v.Payment.PaymentIntent.ID), InvoiceDigest: s.digest(v.Invoice.ID)}
	return func(ctx context.Context, q *db.Queries) ([]byte, error) {
		if err := q.RecordIntent(ctx, p); err != nil {
			return nil, err
		}
		return byIntent(ctx, q, p.IntentDigest)
	}, nil
}
