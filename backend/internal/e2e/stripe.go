package e2e

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/stripe/stripe-go/v87"
)

// Shop is one subscription sold through a Stripe Payment Link.
type Shop struct {
	path, scope, name, secret string
	price, link, linkURL      string
	Amount                    int64 // centavos per month
}

func newShop(path, scope, name, secret string, amount int64) Shop {
	return Shop{path: path, scope: scope, name: name, secret: secret, Amount: amount,
		price: "price_e2e_" + name, link: "plink_e2e_" + name, linkURL: "https://buy.stripe.com/test_" + name}
}

func (s Shop) env(values map[string]string, prefix string) {
	values[prefix+"PRICE_ID"], values[prefix+"LINK_ID"], values[prefix+"LINK_URL"] = s.price, s.link, s.linkURL
}

// Event is one Stripe message about a purchase.
type Event struct {
	Type   string
	Object Body
}

// Sale is one monthly subscription as Stripe holds it after a checkout.
type Sale struct {
	shop      Shop
	reference string
	id        string
	now       time.Time
}

// NewSale starts from the address that the checkout route returned, which must
// be this shop's payment link and carry the buyer's reference.
func (s Shop) NewSale(t T, checkout string) Sale {
	t.Helper()
	at, err := url.Parse(checkout)
	if err != nil {
		t.Fatalf("checkout address: %v", err)
	}
	reference := at.Query().Get("client_reference_id")
	at.RawQuery = ""
	if at.String() != s.linkURL || reference == "" {
		t.Fatalf("checkout sends the buyer to %q, want %q with a reference", checkout, s.linkURL)
	}
	return Sale{shop: s, reference: reference, id: "e2e" + hex.EncodeToString(randomBytes(t, 8)), now: time.Now()}
}

func (s Sale) metadata() Body {
	return Body{"app": "abastevo", "abastevo_billing_scope": s.shop.scope}
}

// Paid lists the events of a paid checkout in the order Stripe usually sends
// them. Stripe promises neither the order nor a single delivery.
func (s Sale) Paid() []Event {
	start, end := s.now.Add(-time.Minute).Unix(), s.now.AddDate(0, 0, 30).Unix()
	return []Event{
		{"checkout.session.completed", Body{
			"object": "checkout.session", "id": "cs_test_" + s.id, "mode": "subscription", "livemode": false, "status": "complete", "payment_status": "paid",
			"customer": "cus_" + s.id, "subscription": "sub_" + s.id, "invoice": "in_" + s.id, "amount_total": s.shop.Amount, "currency": "brl",
			"payment_link": s.shop.link, "client_reference_id": s.reference, "payment_method_types": []string{"card"}, "metadata": s.metadata(),
		}},
		{"customer.subscription.created", s.subscription("active")},
		{"invoice.paid", Body{
			"object": "invoice", "id": "in_" + s.id, "customer": "cus_" + s.id, "livemode": false, "billing_reason": "subscription_create", "status": "paid",
			"collection_method": "charge_automatically", "amount_due": s.shop.Amount, "amount_paid": s.shop.Amount, "amount_remaining": 0, "currency": "brl",
			"status_transitions": Body{"paid_at": start},
			"parent":             Body{"type": "subscription_details", "subscription_details": Body{"subscription": "sub_" + s.id, "metadata": s.metadata()}},
			"lines": Body{"has_more": false, "data": []Body{{
				"amount": s.shop.Amount, "currency": "brl", "quantity": 1, "period": Body{"start": start, "end": end},
				"parent":  Body{"type": "subscription_item_details", "subscription_item_details": Body{"proration": false, "subscription": "sub_" + s.id}},
				"pricing": Body{"price_details": Body{"price": s.shop.price}},
			}}},
		}},
		{"invoice_payment.paid", Body{
			"object": "invoice_payment", "id": "inpay_" + s.id, "invoice": "in_" + s.id, "is_default": true, "amount_paid": s.shop.Amount, "currency": "brl",
			"status": "paid", "livemode": false, "payment": Body{"type": "payment_intent", "payment_intent": "pi_" + s.id},
		}},
	}
}

func (s Sale) subscription(status string) Body {
	return Body{
		"object": "subscription", "id": "sub_" + s.id, "livemode": false, "customer": "cus_" + s.id, "status": status, "currency": "brl",
		"collection_method": "charge_automatically", "cancel_at_period_end": false, "metadata": s.metadata(),
		"items": Body{"has_more": false, "data": []Body{{"quantity": 1, "price": Body{"id": s.shop.price, "currency": "brl", "unit_amount": s.shop.Amount,
			"recurring": Body{"interval": "month", "interval_count": 1, "usage_type": "licensed"}}}}},
	}
}

// Refunded returns the money of the whole month.
func (s Sale) Refunded() Event {
	return Event{"charge.refunded", Body{"object": "charge", "currency": "brl", "amount": s.shop.Amount, "amount_refunded": s.shop.Amount,
		"livemode": false, "payment_intent": "pi_" + s.id}}
}

// Ended closes the subscription at Stripe.
func (s Sale) Ended() Event {
	return Event{"customer.subscription.deleted", s.subscription("canceled")}
}

// Reversed returns the events in the opposite order.
func Reversed(events []Event) []Event {
	out := make([]Event, 0, len(events))
	for i := len(events) - 1; i >= 0; i-- {
		out = append(out, events[i])
	}
	return out
}

// Deliver sends every event twice, as Stripe does when an answer is lost.
func (s Sale) Deliver(c *Client, events ...Event) {
	c.t.Helper()
	for _, event := range events {
		body := s.message(c.t, event)
		for range 2 {
			c.Send(s.signed(c, body, s.shop.secret, time.Now())).Want(http.StatusOK)
		}
	}
}

// DeliverForged sends an event whose signature another secret made, and one
// whose signature is too old.
func (s Sale) DeliverForged(c *Client, event Event) {
	c.t.Helper()
	body := s.message(c.t, event)
	c.Send(s.signed(c, body, "whsec_"+secret(), time.Now())).Want(http.StatusBadRequest)
	c.Send(s.signed(c, body, s.shop.secret, time.Now().Add(-time.Hour))).Want(http.StatusBadRequest)
}

func (s Sale) message(t T, event Event) []byte {
	t.Helper()
	raw, err := json.Marshal(Body{
		"id": "evt_" + hex.EncodeToString(randomBytes(t, 12)), "object": "event", "api_version": stripe.APIVersion, "type": event.Type,
		"livemode": false, "created": time.Now().Unix(), "data": Body{"object": event.Object},
	})
	if err != nil {
		t.Fatalf("event: %v", err)
	}
	return raw
}

// signed follows Stripe's published signature scheme.
func (s Sale) signed(c *Client, body []byte, secret string, at time.Time) *http.Request {
	stamp := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "."))
	mac.Write(body)
	request := c.Request(http.MethodPost, s.shop.path, body)
	request.Header.Set("Stripe-Signature", "t="+stamp+",v1="+hex.EncodeToString(mac.Sum(nil)))
	return request
}
