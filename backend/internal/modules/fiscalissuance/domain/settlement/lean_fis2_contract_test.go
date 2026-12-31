package settlement

import (
	"fmt"
	"slices"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanFis2CheckoutUnbound(t *testing.T) {
	type in struct {
		Issued, Now, Resolved int64
		Facts                 []struct {
			Type     string
			Matching bool
			Created  int64
		}
	}
	type out struct {
		State    string
		Released bool
	}
	leancontract.Replay(t, "fis2/checkout-unbound", func(c in) out {
		facts := []Fact{}
		for i, f := range c.Facts {
			id := fmt.Sprint("event", i)
			v := Fact{Type: f.Type, EventID: id, ClientReference: "ref", Session: id, Plan: "STARTER", Amount: 29990, CreatedUnix: f.Created, Valid: true}
			switch f.Type {
			case "checkout.session.expired":
				v.Status = "expired"
			case "checkout.session.completed": // Of another reservation, or without its reference.
				v.Status, v.ClientReference, v.Subscription, v.Customer, v.Invoice = "complete", "other", "sub", "cus", "inv"
			case "charge.refunded", "invoice_payment.paid":
				v.ClientReference, v.PaymentIntent = "", "pi"
			}
			if !f.Matching {
				v.ClientReference = ""
			}
			facts = append(facts, v)
		}
		got := out{State: Resolve(c.Now, c.Issued, "ref", "STARTER", 29990, facts), Released: Released(c.Now, c.Issued, c.Resolved, facts)}
		slices.Reverse(facts)
		if Resolve(c.Now, c.Issued, "ref", "STARTER", 29990, facts) != got.State {
			t.Error("the order of arrival changed the state")
		}
		return got
	})
}

type leanTerm struct {
	Issued, Now, Start, Stop int64
	Status                   string
	Cancelling               bool
	Refund, Dispute          string
	Failed                   bool
	Subscription, Invoice    string
	Payment                  bool
}

// facts writes the provider events that this knowledge comes from.
func (c leanTerm) facts() []Fact {
	const amount = int64(29990)
	sub := Fact{Type: "customer.subscription.created", EventID: "s", Customer: "cus", Subscription: "sub", Invoice: "inv", Plan: "STARTER",
		Status: "active", Amount: amount, CreatedUnix: c.Start + 13, StartUnix: c.Start, EndUnix: c.Stop, Valid: true}
	paid := Fact{Type: "invoice.paid", EventID: "i", Customer: "cus", Subscription: "sub", Invoice: "inv", Plan: "STARTER", Status: "paid",
		Amount: amount, CreatedUnix: c.Start + 14, PaidUnix: c.Start + 10, StartUnix: c.Start, EndUnix: c.Stop, Valid: true, Initial: true}
	pay := Fact{Type: "invoice_payment.paid", EventID: "p", Invoice: "inv", PaymentIntent: "pi", Plan: "STARTER", Amount: amount, Status: "paid",
		CreatedUnix: c.Start + 11, Valid: true}
	out := []Fact{{Type: "checkout.session.completed", EventID: "c", ClientReference: "ref", Session: "sess", Customer: "cus", Subscription: "sub",
		Invoice: "inv", Plan: "STARTER", Status: "complete", Amount: amount, CreatedUnix: c.Start + 15, Valid: true}, sub, paid, pay}
	if c.Status != "active" || c.Cancelling {
		last := sub
		last.Type, last.EventID, last.Status, last.Cancelling, last.CreatedUnix = "customer.subscription.updated", "k", c.Status, c.Cancelling, c.Stop-100
		out = append(out, last)
	}
	if c.Failed {
		first := paid
		first.Type, first.EventID, first.Status, first.PaidUnix, first.CreatedUnix = "invoice.payment_failed", "f", "open", 0, c.Start+12
		out = append(out, first)
	}
	if c.Refund != "" {
		back := Fact{Type: "charge.refunded", EventID: "r", Charge: "ch", PaymentIntent: "pi", Amount: amount, Refunded: amount, CreatedUnix: c.Start + 900, Valid: true}
		if c.Refund == "partial" {
			back.Refunded--
		}
		out = append(out, back)
	}
	if c.Dispute != "" {
		open := Fact{Type: "charge.dispute.created", EventID: "d", Charge: "ch", PaymentIntent: "pi", Dispute: "dp", Amount: amount,
			Status: "needs_response", Disputed: true, CreatedUnix: c.Start + 950, Valid: true}
		out = append(out, open)
		if c.Dispute != "needs_response" {
			closed := open
			closed.Type, closed.EventID, closed.Status, closed.Disputed, closed.CreatedUnix = "charge.dispute.closed", "w", c.Dispute, c.Dispute != "won", c.Start+960
			out = append(out, closed)
		}
	}
	const month = 31 * 86400
	if c.Subscription != "" {
		next := sub
		next.Type, next.EventID, next.Invoice, next.StartUnix, next.EndUnix, next.CreatedUnix = "customer.subscription.updated", "s2", "inv2", c.Stop, c.Stop+month, c.Stop+30
		if c.Subscription == "adverse" {
			next.Status = "past_due"
		}
		out = append(out, next)
	}
	if c.Invoice != "" {
		next := paid
		next.EventID, next.Invoice, next.StartUnix, next.EndUnix, next.CreatedUnix, next.PaidUnix, next.Initial = "i2", "inv2", c.Stop, c.Stop+month, c.Stop+22, c.Stop+20, false
		if c.Invoice == "adverse" {
			next.Type, next.Status, next.PaidUnix = "invoice.payment_failed", "open", 0
		}
		out = append(out, next)
	}
	if c.Payment {
		next := pay
		next.EventID, next.Invoice, next.PaymentIntent, next.CreatedUnix = "p2", "inv2", "pi2", c.Stop+20
		out = append(out, next)
	}
	return out
}

func TestLeanFis2CheckoutTerm(t *testing.T) {
	type out struct {
		State       string
		Start, Stop int64
	}
	leancontract.Replay(t, "fis2/checkout-term", func(c leanTerm) out {
		facts := c.facts()
		var got out
		got.State, got.Start, got.Stop = ResolveTerm(c.Now, c.Issued, "ref", "STARTER", 29990, facts)
		slices.Reverse(facts)
		if state, start, stop := ResolveTerm(c.Now, c.Issued, "ref", "STARTER", 29990, facts); (out{state, start, stop}) != got {
			t.Error("the order of arrival changed the answer")
		}
		return got
	})
}

func TestLeanFis2CheckoutRenews(t *testing.T) {
	type in struct {
		Closed bool
		Facts  []struct {
			Checkout     bool
			Subscription int
			Valid        bool
			Created      int64
			Cancels      bool
		}
	}
	leancontract.Replay(t, "fis2/checkout-renews", func(c in) bool {
		// The snapshot that cancels is terminal in one run and scheduled in the other.
		run := func(terminal bool) bool {
			facts := []Fact{}
			for _, f := range c.Facts {
				v := Fact{Type: "customer.subscription.updated", Status: "active", Valid: f.Valid, CreatedUnix: f.Created}
				if f.Checkout {
					v.Type, v.Status = "checkout.session.completed", "complete"
				}
				if f.Subscription != 0 {
					v.Subscription = fmt.Sprint("sub", f.Subscription)
				}
				if f.Cancels && terminal {
					v.Type, v.Status = "customer.subscription.deleted", "canceled"
				} else {
					v.Cancelling = f.Cancels
				}
				facts = append(facts, v)
			}
			if c.Closed {
				if Renews(Ended, facts) != Renews(Abandoned, facts) {
					t.Error("the two closed states differ")
				}
				return Renews(Ended, facts)
			}
			got := Renews(Review, facts)
			for _, state := range []string{Unpaid, Active, Grace, "OTHER"} {
				if Renews(state, facts) != got {
					t.Error("an open state changed the answer")
				}
			}
			return got
		}
		got := run(true)
		if run(false) != got {
			t.Error("a scheduled cancellation and a final one differ")
		}
		return got
	})
}
