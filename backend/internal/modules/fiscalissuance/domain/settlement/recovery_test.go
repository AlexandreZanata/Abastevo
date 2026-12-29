package settlement

import (
	"slices"
	"testing"
)

const abandonedAt = issued + AbandonAfterSeconds

func expiredSession() Fact {
	return Fact{Type: "checkout.session.expired", EventID: "x", ClientReference: ref, Session: "sess-x", Plan: plan,
		Status: "expired", Amount: price, CreatedUnix: issued + 86400, Valid: true}
}

// B-BR-FIS-110. Only a matching signed expiry closes an unbound reservation,
// and never before every session opened in the window could have expired.
func TestSignedExpiryClosesOnlyAnUnboundReservation(t *testing.T) {
	expired := []Fact{expiredSession()}
	assertState(t, issued+ReferenceLifetimeSeconds-1, Unpaid, expired)
	assertState(t, abandonedAt-1, Review, expired)
	assertState(t, abandonedAt, Abandoned, expired)
	assertState(t, abandonedAt+90*86400, Abandoned, expired)
	assertState(t, abandonedAt, Review, nil)
	for name, edit := range map[string]func(*Fact){
		"invalid":        func(f *Fact) { f.Valid = false },
		"reference":      func(f *Fact) { f.ClientReference = "other" },
		"no reference":   func(f *Fact) { f.ClientReference = "" },
		"plan":           func(f *Fact) { f.Plan = "SCALE" },
		"amount":         func(f *Fact) { f.Amount-- },
		"status":         func(f *Fact) { f.Status = "open" },
		"session":        func(f *Fact) { f.Session = "" },
		"event":          func(f *Fact) { f.EventID = "" },
		"before issue":   func(f *Fact) { f.CreatedUnix = issued - 1 },
		"after now":      func(f *Fact) { f.CreatedUnix = abandonedAt + 1 },
		"payment intent": func(f *Fact) { f.PaymentIntent = "pi" },
		"subscription":   func(f *Fact) { f.Subscription = "sub" },
	} {
		t.Run(name, func(t *testing.T) {
			f := expiredSession()
			edit(&f)
			assertState(t, abandonedAt, Review, []Fact{f})
		})
	}
	// Payment evidence without its checkout is not an abandoned attempt.
	assertState(t, abandonedAt, Review, append(initial()[1:], expiredSession()))
}

func TestCompletionTakesPrecedenceOverExpiry(t *testing.T) {
	// Another tab can expire after the owner paid in the first one.
	assertState(t, abandonedAt, Active, append(initial(), expiredSession()))
	// Late delivery of a payment completed inside the window.
	if Released(abandonedAt+10, issued, abandonedAt, initial()) {
		t.Fatal("an operator resolution hid a completed checkout")
	}
	// One session cannot both expire and complete.
	same := expiredSession()
	same.Session = "sess"
	assertState(t, abandonedAt, Review, append(initial(), same))
	late := initial()
	late[0].CreatedUnix = issued + ReferenceLifetimeSeconds
	assertState(t, abandonedAt, Review, append(late, expiredSession()))
}

// B-BR-FIS-111.
func TestOperatorResolutionNeedsTheFullWaitAndNoPaymentEvidence(t *testing.T) {
	for _, tc := range []struct {
		name          string
		now, resolved int64
		facts         []Fact
		want          bool
	}{
		{"unresolved", abandonedAt, 0, nil, false},
		{"too early", abandonedAt + 5, abandonedAt - 1, nil, false},
		{"exact second", abandonedAt, abandonedAt, nil, true},
		{"later", abandonedAt + 86400, abandonedAt, nil, true},
		{"from the future", abandonedAt, abandonedAt + 1, nil, false},
		{"unmatched expiry", abandonedAt, abandonedAt, []Fact{{Type: "checkout.session.expired"}}, true},
		{"completed", abandonedAt, abandonedAt, initial()[:1], false},
		{"refund", abandonedAt, abandonedAt, []Fact{{Type: "charge.refunded"}}, false},
		{"unknown", abandonedAt, abandonedAt, []Fact{{Type: "other"}}, false},
	} {
		if got := Released(tc.now, issued, tc.resolved, tc.facts); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func assertTerm(t *testing.T, at int64, want string, from, until int64, facts []Fact) {
	t.Helper()
	facts = slices.Clone(facts)
	for range 2 {
		state, a, b := ResolveTerm(at, issued, ref, plan, price, facts)
		if state != want || a != from || b != until {
			t.Fatalf("got %s [%d,%d), want %s [%d,%d)", state, a, b, want, from, until)
		}
		slices.Reverse(facts)
	}
}

// B-BR-FIS-112. Grace covers missing evidence, never adverse evidence.
func TestRenewalGraceEndsAtTheExactSecond(t *testing.T) {
	last := end + RenewalGraceSeconds
	assertTerm(t, end-1, Active, start, end, initial())
	assertTerm(t, end, Grace, start, end, initial())
	assertTerm(t, last-1, Grace, start, end, initial())
	assertTerm(t, last, Review, 0, 0, initial())
	assertTerm(t, last+86400, Review, 0, 0, initial())

	// Every incomplete part of the next term, in any combination.
	next := renewal()[4:]
	for mask := range 7 {
		facts := initial()
		for i, f := range next {
			if mask&(1<<i) != 0 {
				facts = append(facts, f)
			}
		}
		assertTerm(t, end+60, Grace, start, end, facts)
		assertTerm(t, last, Review, 0, 0, facts)
	}
	assertTerm(t, end+60, Active, end, end+31*86400, renewal())
	// A later paid term can enter grace on its own evidence.
	second := end + 31*86400
	assertTerm(t, second+RenewalGraceSeconds-1, Grace, end, second, renewal())
	assertTerm(t, second+RenewalGraceSeconds, Review, 0, 0, renewal())
}

func TestAdverseEvidenceRefusesGrace(t *testing.T) {
	at := end + 100
	add := func(facts ...Fact) []Fact { return append(initial(), facts...) }
	sub, inv, pay := renewal()[4], renewal()[5], renewal()[6]
	with := func(f Fact, edit func(*Fact)) Fact { edit(&f); return f }
	refund := Fact{Type: "charge.refunded", EventID: "r", Charge: "ch", PaymentIntent: "pi", Amount: price, Refunded: 1, CreatedUnix: start + 900, Valid: true}
	dispute := Fact{Type: "charge.dispute.created", EventID: "d", Charge: "ch", PaymentIntent: "pi", Dispute: "dp", Amount: price, Status: "needs_response", Disputed: true, CreatedUnix: start + 900, Valid: true}
	won := with(dispute, func(f *Fact) {
		f.Type, f.EventID, f.Status, f.Disputed, f.CreatedUnix = "charge.dispute.closed", "w", "won", false, start+950
	})
	failed := with(initial()[2], func(f *Fact) {
		f.Type, f.EventID, f.Status, f.PaidUnix, f.CreatedUnix = "invoice.payment_failed", "f", "open", 0, start+12
	})
	cancelling := with(initial()[1], func(f *Fact) {
		f.Type, f.EventID, f.Cancelling, f.CreatedUnix = "customer.subscription.updated", "k", true, end-10
	})
	for name, facts := range map[string][]Fact{
		"partial refund":          add(refund),
		"full refund":             add(with(refund, func(f *Fact) { f.Refunded = price })),
		"open dispute":            add(dispute),
		"won dispute":             add(dispute, won),
		"earlier failure":         add(failed),
		"scheduled cancellation":  add(cancelling),
		"renewal failed":          add(with(inv, func(f *Fact) { f.Type, f.Status, f.PaidUnix = "invoice.payment_failed", "open", 0 })),
		"renewal past due":        add(with(sub, func(f *Fact) { f.Status = "past_due" })),
		"renewal cancelling":      add(with(sub, func(f *Fact) { f.Cancelling = true })),
		"renewal invalid":         add(with(sub, func(f *Fact) { f.Valid = false })),
		"renewal other plan":      add(with(sub, func(f *Fact) { f.Plan = "SCALE" })),
		"renewal other customer":  add(with(sub, func(f *Fact) { f.Customer = "other" })),
		"renewal gap":             add(with(sub, func(f *Fact) { f.StartUnix++ })),
		"renewal keeps invoice":   add(with(sub, func(f *Fact) { f.Invoice = "inv" })),
		"renewal without invoice": add(with(sub, func(f *Fact) { f.Invoice = "" })),
		"renewal from the past":   add(with(sub, func(f *Fact) { f.CreatedUnix = end - 1 })),
		"renewal from the future": add(with(sub, func(f *Fact) { f.CreatedUnix = at + 1 })),
		"renewal initial invoice": add(with(inv, func(f *Fact) { f.Initial = true })),
		"renewal paid early":      add(with(inv, func(f *Fact) { f.PaidUnix = end - 1 })),
		"renewal ends differ":     add(sub, with(inv, func(f *Fact) { f.EndUnix++ })),
		"renewal names differ":    add(sub, with(inv, func(f *Fact) { f.Invoice = "inv3" })),
		"renewal shared event":    add(sub, with(inv, func(f *Fact) { f.EventID = "s2" })),
		"renewal reused intent":   add(sub, with(pay, func(f *Fact) { f.PaymentIntent = "pi" })),
		"renewal payment invalid": add(sub, with(pay, func(f *Fact) { f.Valid = false })),
		"renewal payment amount":  add(sub, with(pay, func(f *Fact) { f.Amount-- })),
		"renewal two intents":     add(sub, pay, with(pay, func(f *Fact) { f.EventID, f.PaymentIntent = "p3", "pi3" })),
		"renewal refunded":        add(sub, pay, with(refund, func(f *Fact) { f.PaymentIntent = "pi2" })),
		"renewal disputed":        add(sub, pay, with(dispute, func(f *Fact) { f.PaymentIntent = "pi2" })),
		"renewal foreign invoice": add(sub, with(inv, func(f *Fact) { f.Subscription = "other" })),
		"missing first payment":   initial()[:3],
	} {
		t.Run(name, func(t *testing.T) { assertTerm(t, at, Review, 0, 0, facts) })
	}
	ended := with(initial()[1], func(f *Fact) {
		f.Type, f.EventID, f.Status, f.CreatedUnix = "customer.subscription.deleted", "e", "canceled", end+1
	})
	assertTerm(t, at, Ended, 0, 0, add(ended))
	unrelated := with(refund, func(f *Fact) { f.PaymentIntent = "foreign" })
	assertTerm(t, at, Grace, start, end, add(unrelated))
}

// B-BR-FIS-113.
func TestFullRefundEndsOnlyATerminalSubscription(t *testing.T) {
	full := Fact{Type: "charge.refunded", EventID: "r", Charge: "ch", PaymentIntent: "pi", Amount: price, Refunded: price, CreatedUnix: start + 60, Valid: true}
	canceled := initial()[1]
	canceled.Type, canceled.EventID, canceled.Status, canceled.CreatedUnix = "customer.subscription.deleted", "e", "canceled", start+61
	with := func(f Fact, edit func(*Fact)) Fact { edit(&f); return f }
	partial := with(full, func(f *Fact) { f.EventID, f.Refunded, f.CreatedUnix = "r0", 500, start+59 })
	dispute := Fact{Type: "charge.dispute.closed", EventID: "d", Charge: "ch", PaymentIntent: "pi", Dispute: "dp", Amount: price, Status: "lost", Disputed: true, CreatedUnix: start + 62, Valid: true}
	for _, tc := range []struct {
		name  string
		want  string
		facts []Fact
	}{
		{"active subscription", Review, []Fact{full}},
		{"terminal", Ended, []Fact{full, canceled}},
		{"partial then full", Ended, []Fact{partial, full, canceled}},
		{"same second partial and full", Ended, []Fact{with(partial, func(f *Fact) { f.CreatedUnix = full.CreatedUnix }), full, canceled}},
		{"partial only", Review, []Fact{partial, canceled}},
		{"reduced later", Review, []Fact{full, with(partial, func(f *Fact) { f.CreatedUnix = start + 70 }), canceled}},
		{"other charge", Review, []Fact{full, with(partial, func(f *Fact) { f.Charge = "ch2" }), canceled}},
		{"other amount", Review, []Fact{with(full, func(f *Fact) { f.Amount, f.Refunded = 59990, 59990 }), canceled}},
		{"invalid", Review, []Fact{with(full, func(f *Fact) { f.Valid = false }), canceled}},
		{"no charge", Review, []Fact{with(full, func(f *Fact) { f.Charge = "" }), canceled}},
		{"lost dispute", Review, []Fact{full, dispute, canceled}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertTerm(t, now, tc.want, 0, 0, append(initial(), tc.facts...))
		})
	}
}

// B-BR-FIS-114.
func TestRenewsUntilASignedCancellation(t *testing.T) {
	cancelling := initial()[1]
	cancelling.Type, cancelling.EventID, cancelling.Cancelling = "customer.subscription.updated", "k", true
	cancelling.CreatedUnix++
	withdrawn := cancelling
	withdrawn.EventID, withdrawn.Cancelling = "w", false
	withdrawn.CreatedUnix++
	conflict := cancelling
	conflict.EventID, conflict.Cancelling = "c", false
	invalid := withdrawn
	invalid.Valid = false
	other, unbound := initial()[0], initial()[0]
	other.EventID, other.Subscription = "c2", "sub2"
	unbound.EventID, unbound.Subscription = "c3", ""
	for _, tc := range []struct {
		name, state string
		facts       []Fact
		want        bool
	}{
		{"pending", Unpaid, nil, true},
		{"abandoned", Abandoned, nil, false},
		{"ended", Ended, initial(), false},
		{"active", Active, initial(), true},
		{"grace", Grace, initial(), true},
		{"review without evidence", Review, nil, true},
		{"cancelling", Active, append(initial(), cancelling), false},
		{"review cancelling", Review, append(initial(), cancelling), false},
		{"withdrawn", Active, append(initial(), cancelling, withdrawn), true},
		{"same second conflict", Review, append(initial(), cancelling, conflict), true},
		{"later invalid snapshot", Review, append(initial(), cancelling, invalid), true},
		{"another checkout still charging", Review, append(append(initial(), cancelling), other), true},
		{"checkout without subscription", Review, append(append(initial(), cancelling), unbound), true},
		{"unknown state", "OTHER", nil, true},
	} {
		facts := slices.Clone(tc.facts)
		for range 2 {
			if got := Renews(tc.state, facts); got != tc.want {
				t.Errorf("%s: got %v", tc.name, got)
			}
			slices.Reverse(facts)
		}
	}
}
