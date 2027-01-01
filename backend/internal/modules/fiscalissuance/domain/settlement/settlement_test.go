package settlement

import (
	"slices"
	"testing"
)

const (
	issued = int64(1_800_000_000)
	start  = issued + 10
	end    = start + 30*86400
	now    = start + 120
	price  = int64(29990)
	plan   = "STARTER"
	ref    = "ref-a"
)

func initial() []Fact {
	return []Fact{
		{Type: "checkout.session.completed", EventID: "c", ClientReference: ref, Session: "sess", Customer: "cus", Subscription: "sub", Invoice: "inv", Plan: plan, Status: "complete", Amount: price, CreatedUnix: start + 15, Valid: true},
		{Type: "customer.subscription.created", EventID: "s", Customer: "cus", Subscription: "sub", Invoice: "inv", Plan: plan, Status: "active", Amount: price, CreatedUnix: start + 13, StartUnix: start, EndUnix: end, Valid: true},
		{Type: "invoice.paid", EventID: "i", Customer: "cus", Subscription: "sub", Invoice: "inv", Plan: plan, Status: "paid", Amount: price, CreatedUnix: start + 14, PaidUnix: start + 10, StartUnix: start, EndUnix: end, Valid: true, Initial: true},
		{Type: "invoice_payment.paid", EventID: "p", Invoice: "inv", PaymentIntent: "pi", Plan: plan, Amount: price, Status: "paid", CreatedUnix: start + 11, Valid: true},
	}
}

func renewal() []Fact {
	all := initial()
	sub, inv, pay := all[1], all[2], all[3]
	sub.EventID, sub.Type, sub.Invoice, sub.StartUnix, sub.EndUnix, sub.CreatedUnix = "s2", "customer.subscription.updated", "inv2", end, end+31*86400, end+30
	inv.EventID, inv.Invoice, inv.StartUnix, inv.EndUnix, inv.CreatedUnix, inv.PaidUnix, inv.Initial = "i2", "inv2", end, sub.EndUnix, end+22, end+20, false
	pay.EventID, pay.Invoice, pay.PaymentIntent, pay.CreatedUnix = "p2", "inv2", "pi2", end+20
	return append(all, sub, inv, pay)
}

func assertState(t *testing.T, at int64, want string, facts []Fact) {
	t.Helper()
	original := slices.Clone(facts)
	got := Resolve(at, issued, ref, plan, price, facts)
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	state, from, until := ResolveTerm(at, issued, ref, plan, price, facts)
	if state != want || state != Active && state != Grace && (from != 0 || until != 0) {
		t.Fatalf("invalid term for %s: got %s [%d,%d)", want, state, from, until)
	}
	if !slices.Equal(original, facts) {
		t.Fatal("changed caller's facts")
	}
	slices.Reverse(original)
	if got := Resolve(at, issued, ref, plan, price, original); got != want {
		t.Fatalf("reverse delivery got %q, want %q", got, want)
	}
}

// API usage belongs to the verified Stripe subscription interval. Delivery
// time, payment time and a fixed number of days are not billing boundaries.
func TestResolveTermRequiresPaidHalfOpenSubscriptionInterval(t *testing.T) {
	onTime := renewal()
	for i := 4; i < len(onTime); i++ {
		onTime[i].CreatedUnix = end
	}
	onTime[5].PaidUnix = end
	nextEnd := end + 31*86400
	conflict := onTime[4]
	conflict.EventID, conflict.Status = "ambiguous-renewal", "past_due"
	for _, tc := range []struct {
		name        string
		at          int64
		facts       []Fact
		state       string
		from, until int64
	}{
		{"initial", now, initial(), Active, start, end},
		{"last paid second", end - 1, initial(), Active, start, end},
		{"expired without renewal", end, initial(), Grace, start, end},
		{"grace over without renewal", end + RenewalGraceSeconds, initial(), Review, 0, 0},
		{"first renewal second", end, onTime, Active, end, nextEnd},
		{"late renewal evidence", end + 100, renewal(), Active, end, nextEnd},
		{"last renewal second", nextEnd - 1, onTime, Active, end, nextEnd},
		{"expired renewal", nextEnd, onTime, Grace, end, nextEnd},
		{"grace over after renewal", nextEnd + RenewalGraceSeconds, onTime, Review, 0, 0},
		{"incomplete renewal", end, onTime[:6], Grace, start, end},
		{"grace over with incomplete renewal", end + RenewalGraceSeconds, onTime[:6], Review, 0, 0},
		{"contradictory renewal", end, append(slices.Clone(onTime), conflict), Review, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reversed := slices.Clone(tc.facts)
			slices.Reverse(reversed)
			for _, facts := range [][]Fact{tc.facts, reversed} {
				state, from, until := ResolveTerm(tc.at, issued, ref, plan, price, facts)
				if state != tc.state || from != tc.from || until != tc.until || Resolve(tc.at, issued, ref, plan, price, facts) != state {
					t.Fatalf("got %s [%d,%d), want %s [%d,%d)", state, from, until, tc.state, tc.from, tc.until)
				}
			}
		})
	}
}

func TestOnlyCheckoutCanBind(t *testing.T) {
	all := initial()
	assertState(t, now, "UNPAID", nil)
	assertState(t, now, "UNPAID", all[1:])
	assertState(t, now, "ACTIVE", all)
	for i := 1; i < len(all); i++ {
		assertState(t, now, "REVIEW", slices.Delete(initial(), i, i+1))
	}
	for _, delta := range []int64{-1, 1800, 1801} {
		facts := initial()
		facts[0].CreatedUnix = issued + delta
		assertState(t, issued+2000, "REVIEW", facts)
	}
	all[0].CreatedUnix = issued + 1799
	assertState(t, issued+1800, "ACTIVE", all)
	if Resolve(now, issued, "other", plan, price, all) != "UNPAID" {
		t.Fatal("foreign reference matched")
	}
	if Resolve(now, issued, ref, plan, price+1, initial()) != "REVIEW" {
		t.Fatal("price drift admitted")
	}
}

func TestUnboundReservationNeedsReconciliationAfterExpiry(t *testing.T) {
	expires := issued + ReferenceLifetimeSeconds
	for _, events := range [][]Fact{nil, initial()[1:]} {
		assertState(t, expires-1, Unpaid, events)
		assertState(t, expires, Review, events)
		assertState(t, expires+86400, Review, events)
		assertState(t, issued-1, Review, events)
	}
	// The provider confirmed payment in time but delivered its event late.
	assertState(t, expires+86400, Active, initial())
}

func TestRejectPartialOrConflictingEvidence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		index int
		edit  func(*Fact)
	}{
		{"session", 0, func(f *Fact) { f.Session = "" }},
		{"checkout status", 0, func(f *Fact) { f.Status = "open" }},
		{"customer", 1, func(f *Fact) { f.Customer = "other" }},
		{"billing period", 1, func(f *Fact) { f.StartUnix++ }},
		{"latest invoice", 1, func(f *Fact) { f.Invoice = "other" }},
		{"paused", 1, func(f *Fact) { f.Status = "paused" }},
		{"past due", 1, func(f *Fact) { f.Status = "past_due" }},
		{"invoice subscription", 2, func(f *Fact) { f.Subscription = "other" }},
		{"missing initial", 2, func(f *Fact) { f.Initial = false }},
		{"not paid", 2, func(f *Fact) { f.Status = "open" }},
		{"future payment", 2, func(f *Fact) { f.PaidUnix = now + 1 }},
		{"payment without intent", 3, func(f *Fact) { f.PaymentIntent = "" }},
		{"payment status", 3, func(f *Fact) { f.Status = "open" }},
		{"duplicate event identity", 3, func(f *Fact) { f.EventID = "i" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := initial()
			tc.edit(&facts[tc.index])
			assertState(t, now, "REVIEW", facts)
		})
	}
	for i := range initial() {
		for _, edit := range []func(*Fact){
			func(f *Fact) { f.Valid = false }, func(f *Fact) { f.EventID = "" }, func(f *Fact) { f.Plan = "SCALE" },
			func(f *Fact) { f.Amount-- }, func(f *Fact) { f.CreatedUnix = now + 1 },
		} {
			facts := initial()
			edit(&facts[i])
			assertState(t, now, "REVIEW", facts)
		}
	}
}

func TestRejectCompetingCheckoutAndReusedPayment(t *testing.T) {
	all := initial()
	for _, edit := range []func(*Fact){
		func(*Fact) {},
		func(f *Fact) { f.EventID = "new"; f.Session = "another" },
		func(f *Fact) { f.EventID = "new"; f.ClientReference = "other"; f.Session = "another" },
		func(f *Fact) {
			f.EventID = "new"
			f.ClientReference = "other"
			f.Subscription = "other"
			f.Invoice = "other"
		},
		func(f *Fact) { f.EventID = "new"; f.Subscription = "other"; f.Session = "other"; f.Invoice = "other" },
	} {
		c := all[0]
		edit(&c)
		assertState(t, now, "REVIEW", append(all, c))
	}
	other := all[3]
	other.EventID, other.PaymentIntent = "p2", "different"
	assertState(t, now, "REVIEW", append(all, other))
	other.PaymentIntent, other.Invoice = "pi", "other"
	assertState(t, now, "REVIEW", append(all, other))
	other.PaymentIntent = "foreign"
	assertState(t, now, "ACTIVE", append(all, other))
}

func TestSnapshotOrderAndExpiry(t *testing.T) {
	// A missing renewal event does not end the upstream subscription.
	assertState(t, end, "GRACE", initial())
	assertState(t, end+RenewalGraceSeconds, "REVIEW", initial())
	all := initial()
	change := all[1]
	change.Type, change.EventID = "customer.subscription.updated", "s2"
	assertState(t, now, "ACTIVE", append(all, change))
	change.Status = "past_due"
	assertState(t, now, "REVIEW", append(all, change))
	change.CreatedUnix--
	assertState(t, now, "ACTIVE", append(all, change))
	change.CreatedUnix += 2
	assertState(t, now, "REVIEW", append(all, change))
	change.Status, change.Cancelling = "active", true
	assertState(t, end-1, "ACTIVE", append(all, change))
	// A scheduled cancellation can be withdrawn or apply to a later term.
	assertState(t, end, "REVIEW", append(all, change))
	assertState(t, end+86400, "REVIEW", append(all, change))
	change.Type, change.Status = "customer.subscription.deleted", "canceled"
	assertState(t, now, "ENDED", append(all, change))
}

// The provider can stamp the first status and the paid one in the same second.
// Only this step has a known order: a subscription never returns to incomplete.
func TestFirstPaymentInTheSecondOfTheSubscription(t *testing.T) {
	first := initial()[1]
	first.EventID, first.Status = "s0", "incomplete"
	with := func(edit func(*Fact)) []Fact {
		f := first
		edit(&f)
		return append(initial(), f)
	}
	paid := with(func(*Fact) {})
	assertState(t, now, Active, paid)
	assertState(t, now, Active, with(func(f *Fact) { f.CreatedUnix-- }))
	// The newer snapshot still decides when the seconds differ.
	assertState(t, now, Review, with(func(f *Fact) { f.CreatedUnix++ }))
	for i, name := range []string{"checkout", "subscription", "invoice", "payment"} {
		want := Review
		if name == "checkout" {
			want = Unpaid
		}
		t.Run("without the "+name, func(t *testing.T) { assertState(t, now, want, slices.Delete(slices.Clone(paid), i, i+1)) })
	}
	for name, edit := range map[string]func(*Fact){
		"another term":           func(f *Fact) { f.EndUnix++ },
		"another invoice":        func(f *Fact) { f.Invoice = "other" },
		"a planned cancellation": func(f *Fact) { f.Cancelling = true },
		"expired":                func(f *Fact) { f.Status = "incomplete_expired" },
		"late":                   func(f *Fact) { f.Status = "past_due" },
	} {
		t.Run(name, func(t *testing.T) {
			assertState(t, now, Review, with(edit))
			f := first
			f.EventID = "s3"
			edit(&f)
			assertState(t, now, Review, append(slices.Clone(paid), f))
		})
	}
	canceled := initial()[1]
	canceled.Type, canceled.EventID, canceled.Status, canceled.CreatedUnix = "customer.subscription.deleted", "end", "canceled", now
	assertState(t, now, Ended, append(slices.Clone(paid), canceled))
	// An end in the second of the first status is not that step.
	for _, status := range []string{"canceled", "incomplete_expired"} {
		ended := slices.Clone(paid)
		ended[1].Status = status
		assertState(t, now, Review, ended)
	}
}

func TestSameSecondFirstPaymentDeliveryPermutations(t *testing.T) {
	first := initial()[1]
	first.EventID, first.Status = "s0", "incomplete"
	assertEveryOrder(t, now, append(initial(), first))
}

func TestRenewalNeedsNewSettlementAndInitialProof(t *testing.T) {
	all := renewal()
	assertState(t, end+100, "ACTIVE", all)
	for _, i := range []int{2, 3} {
		assertState(t, end+100, "REVIEW", slices.Delete(renewal(), i, i+1))
	}
	// Without its own settlement the new term never starts. Only the paid
	// one continues, until the grace ends.
	for _, i := range []int{5, 6} {
		assertState(t, end+100, "GRACE", slices.Delete(renewal(), i, i+1))
		assertState(t, end+RenewalGraceSeconds, "REVIEW", slices.Delete(renewal(), i, i+1))
	}
	all[6].PaymentIntent = "pi"
	assertState(t, end+100, "REVIEW", all)
	all = renewal()
	failed := all[5]
	failed.Type, failed.EventID, failed.Status, failed.PaidUnix = "invoice.payment_failed", "failed", "open", 0
	assertState(t, end+100, "REVIEW", append(all, failed))
	failed.CreatedUnix--
	assertState(t, end+100, "ACTIVE", append(all, failed))
	failed.CreatedUnix += 2
	assertState(t, end+100, "REVIEW", append(all, failed))
}

func TestAdjustmentsMustBeLinkedAndResolved(t *testing.T) {
	all := renewal()
	at := end + 100
	refund := Fact{Type: "charge.refunded", EventID: "r", Charge: "ch", PaymentIntent: "pi", Amount: price, Refunded: 1, CreatedUnix: end + 10, Valid: true}
	assertState(t, at, "REVIEW", append(all, refund))
	refund.PaymentIntent = "pi2"
	assertState(t, at, "REVIEW", append(all, refund))
	refund.PaymentIntent = "other"
	assertState(t, at, "ACTIVE", append(all, refund))
	dispute := Fact{Type: "charge.dispute.created", EventID: "d", Charge: "ch", PaymentIntent: "pi", Dispute: "d1", Amount: price, Status: "needs_response", Disputed: true, CreatedUnix: end + 10, Valid: true}
	assertState(t, at, "REVIEW", append(all, dispute))
	closed := dispute
	closed.Type, closed.Status, closed.Disputed, closed.EventID = "charge.dispute.closed", "won", false, "cl"
	assertState(t, at, "REVIEW", append(all, dispute, closed))
	closed.CreatedUnix++
	assertState(t, at, "ACTIVE", append(all, dispute, closed))
	closed.Status, closed.Disputed = "lost", true
	assertState(t, at, "REVIEW", append(all, dispute, closed))
}

func TestConcurrentReaders(t *testing.T) {
	all := renewal()
	for range 20 {
		t.Run("renewal", func(t *testing.T) { t.Parallel(); assertState(t, end+100, "ACTIVE", all) })
	}
}

func TestCompletedSnapshotsCannotHideSameSecondConflicts(t *testing.T) {
	all := initial()
	failed, paid := all[2], all[2]
	failed.Type, failed.EventID, failed.PaidUnix, failed.Status = "invoice.payment_failed", "failed", 0, "open"
	paid.CreatedUnix, paid.EventID = paid.CreatedUnix+1, "paid-later"
	assertState(t, now, "REVIEW", append(all, failed, paid))

	d := Fact{Type: "charge.dispute.created", EventID: "d", Dispute: "dp", Charge: "ch", PaymentIntent: "pi", Amount: price, CreatedUnix: start + 19, Valid: true, Disputed: true, Status: "needs_response"}
	won := d
	won.Type, won.EventID, won.Disputed, won.Status = "charge.dispute.closed", "won", false, "won"
	later := won
	later.EventID, later.CreatedUnix = "won-later", won.CreatedUnix+1
	assertState(t, now, "REVIEW", append(all, d, won, later))
}

func TestIncompatibleTimelinesAndForeignEvidence(t *testing.T) {
	all := initial()
	for _, edit := range []func(*Fact){
		func(f *Fact) { f.Type = "customer.subscription.deleted" },
		func(f *Fact) { f.Type = "unknown" },
		func(f *Fact) {
			f.EventID = "s0"
			f.Invoice = "future"
			f.StartUnix = end
			f.EndUnix = end + 86400
			f.CreatedUnix--
		},
	} {
		s := all[1]
		edit(&s)
		assertState(t, now, "REVIEW", append(all, s))
	}
	invoice := all[2]
	invoice.EventID = "foreign"
	invoice.Subscription = "not-this-subscriber"
	assertState(t, now, "REVIEW", append(all, invoice))
	invoice.Subscription = "sub"
	invoice.StartUnix = all[0].CreatedUnix + 1
	assertState(t, now, "REVIEW", append(all, invoice))
	invoice = all[2]
	invoice.Type, invoice.EventID = "invoice.payment_failed", "failed"
	assertState(t, now, "REVIEW", append(all, invoice))
	dispute := Fact{Type: "charge.dispute.closed", EventID: "cl", PaymentIntent: "pi", CreatedUnix: start + 24, Valid: true, Status: "won"}
	assertState(t, now, "REVIEW", append(all, dispute))
	if all[0].String() != "[private fiscal settlement fact]" || all[0].GoString() != all[0].String() {
		t.Fatal("ID disclosure")
	}
}

func TestRenewalDeliveryPermutations(t *testing.T) {
	assertEveryOrder(t, end+100, renewal())
}

func assertEveryOrder(t *testing.T, at int64, all []Fact) {
	t.Helper()
	var permutations func(int)
	permutations = func(first int) {
		if first == len(all) {
			if Resolve(at, issued, ref, plan, price, all) != Active {
				t.Fatal("delivery ordering affected a valid term")
			}
			return
		}
		for i := first; i < len(all); i++ {
			all[first], all[i] = all[i], all[first]
			permutations(first + 1)
			all[first], all[i] = all[i], all[first]
		}
	}
	permutations(0)
}

func TestInvoiceAndDisputeIdentityAreImmutable(t *testing.T) {
	all := initial()
	for _, change := range []func(*Fact){
		func(f *Fact) { f.PaidUnix++ }, func(f *Fact) { f.EndUnix++ },
	} {
		duplicate := all[2]
		duplicate.EventID = "second-invoice-observation"
		change(&duplicate)
		assertState(t, now, "REVIEW", append(all, duplicate))
	}
	open := Fact{Type: "charge.dispute.created", EventID: "open", PaymentIntent: "pi", CreatedUnix: start + 24, Valid: true, Status: "needs_response", Disputed: true, Charge: "ch", Dispute: "dp", Amount: price}
	for _, change := range []func(*Fact){
		func(f *Fact) { f.Disputed = true }, func(f *Fact) { f.Charge = "foreign" }, func(f *Fact) { f.Amount-- },
	} {
		close := open
		close.Type, close.Status, close.EventID, close.CreatedUnix, close.Disputed = "charge.dispute.closed", "won", "closed", start+30, false
		change(&close)
		assertState(t, now, "REVIEW", append(all, open, close))
	}
}
