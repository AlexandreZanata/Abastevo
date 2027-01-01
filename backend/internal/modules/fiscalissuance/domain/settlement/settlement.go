package settlement

// Fact is the verified adapter's projection with digests in every ID field.
// Valid includes scope, test-mode, currency, shape and price checks upstream.
type Fact struct {
	Type, EventID, ClientReference, Session, Subscription, Customer, Invoice string
	PaymentIntent, Charge, Dispute, Plan, Status                             string
	CreatedUnix, StartUnix, EndUnix, PaidUnix, Amount, Refunded              int64
	Valid, Initial, Cancelling, Disputed                                     bool
}

func (Fact) String() string     { return "[private fiscal settlement fact]" }
func (f Fact) GoString() string { return f.String() }

const (
	Unpaid = "UNPAID"
	Active = "ACTIVE"
	Grace  = "GRACE"
	Review = "REVIEW"
	Ended  = "ENDED"
	// Abandoned closes one reservation. It is never a company status.
	Abandoned = "ABANDONED"

	ReferenceLifetimeSeconds = 30 * 60
	// AbandonAfterSeconds lets a session opened at the last second of the
	// window reach the provider's 24-hour expiry.
	AbandonAfterSeconds = ReferenceLifetimeSeconds + 24*60*60
	// RenewalGraceSeconds is PENDING OWNER APPROVAL (B-BR-FIS-112). This is
	// the only place that sets the length.
	RenewalGraceSeconds = 6 * 60 * 60

	checkoutType = "checkout.session.completed"
	expiredType  = "checkout.session.expired"
	paymentType  = "invoice_payment.paid"
	paidType     = "invoice.paid"
	failedType   = "invoice.payment_failed"
	refundType   = "charge.refunded"
)

type instant struct {
	id     string
	second int64
}

type evidence struct {
	checkout      Fact
	now, issued   int64
	seen          map[string]Fact
	subscription  Fact
	invoices      map[string]Fact
	invoiceStatus map[instant]string
	paidAt        map[string]int64
	links         map[string]string // invoice to payment intent
}

// Resolve reads an immutable, complete set of observations for one reserved
// checkout. It uses linear time and space in the bounded input size.
func Resolve(now, issued int64, ref, plan string, amount int64, facts []Fact) string {
	state, _, _ := ResolveTerm(now, issued, ref, plan, amount, facts)
	return state
}

// ResolveTerm returns the same state as Resolve. Active carries the current
// paid subscription's [start, end) in Unix seconds and Grace the term that
// just ended. All other states return two zeros, even when a previous term
// was paid.
func ResolveTerm(now, issued int64, ref, plan string, amount int64, facts []Fact) (string, int64, int64) {
	if ref == "" || plan == "" || amount <= 0 || issued <= 0 || now < issued {
		return Review, 0, 0
	}
	var bound Fact
	for _, f := range facts {
		if f.Type == checkoutType && f.ClientReference == ref {
			if bound.Type != "" {
				return Review, 0, 0
			}
			bound = f
		}
	}
	if bound.Type == "" {
		// The reference window limits checkout completion. It says nothing
		// about delivery time or whether the provider accepted payment.
		if now-issued < ReferenceLifetimeSeconds {
			return Unpaid, 0, 0
		}
		if expired(now, issued, ref, plan, amount, facts) {
			return Abandoned, 0, 0
		}
		return Review, 0, 0
	}
	if bound.CreatedUnix < issued || bound.CreatedUnix-issued >= ReferenceLifetimeSeconds ||
		bound.Plan != plan || bound.Amount != amount || bound.Status != "complete" ||
		bound.Session == "" || bound.Subscription == "" || bound.Customer == "" || bound.Invoice == "" {
		return Review, 0, 0
	}
	e, ok := read(now, issued, bound, facts)
	if ok {
		if state := e.state(); state == Active {
			return Active, e.subscription.StartUnix, e.subscription.EndUnix
		} else if state != Review {
			return state, 0, 0
		}
	}
	if start, end, ok := renewalGrace(now, issued, bound, facts); ok {
		return Grace, start, end
	}
	return Review, 0, 0
}

func read(now, issued int64, bound Fact, facts []Fact) (*evidence, bool) {
	e := &evidence{checkout: bound, now: now, issued: issued, seen: make(map[string]Fact),
		invoices: make(map[string]Fact), links: make(map[string]string),
		invoiceStatus: make(map[instant]string), paidAt: make(map[string]int64)}
	return e, e.accept(bound) && e.readSubscription(facts) && e.readPayments(facts)
}

func (e *evidence) accept(f Fact) bool {
	if !f.Valid || f.EventID == "" || f.CreatedUnix < e.issued || f.CreatedUnix > e.now {
		return false
	}
	if prior, ok := e.seen[f.EventID]; ok {
		return prior == f
	}
	e.seen[f.EventID] = f
	return true
}

func (e *evidence) offer(f Fact) bool {
	return f.Amount == e.checkout.Amount && f.Plan == e.checkout.Plan
}

func sameTerm(a, b Fact) bool {
	return a.Invoice == b.Invoice && a.StartUnix == b.StartUnix && a.EndUnix == b.EndUnix
}

func terminal(f Fact) bool {
	return f.Status == "canceled" || f.Status == "incomplete_expired"
}

// activates orders two snapshots of one second. A subscription leaves
// incomplete with its first payment and never returns to it.
func activates(before, after Fact) bool {
	return before.Status == "incomplete" && after.Status == "active"
}

func (e *evidence) readSubscription(facts []Fact) bool {
	b := e.checkout
	snapshots := make(map[int64]Fact)
	periods := make(map[int64]string)
	terminated := false
	for _, f := range facts {
		if f.Subscription != b.Subscription {
			continue
		}
		if f.Type == checkoutType {
			if f != b {
				return false
			}
			continue
		}
		if !e.accept(f) || !e.offer(f) || f.Customer != b.Customer || f.StartUnix <= 0 ||
			f.EndUnix <= f.StartUnix || f.EndUnix-f.StartUnix > 32*86400 {
			return false
		}
		if f.Invoice != "" {
			if id, ok := periods[f.StartUnix]; ok && id != f.Invoice {
				return false
			}
			periods[f.StartUnix] = f.Invoice
		}
		switch f.Type {
		case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
			if f.Type == "customer.subscription.deleted" && !terminal(f) {
				return false
			}
			old, ok := snapshots[f.CreatedUnix]
			if ok && (!sameTerm(f, old) || f.Cancelling != old.Cancelling ||
				f.Status != old.Status && !activates(old, f) && !activates(f, old)) {
				return false
			}
			if ok && activates(f, old) {
				continue
			}
			snapshots[f.CreatedUnix] = f
			terminated = terminated || terminal(f)
			if f.CreatedUnix > e.subscription.CreatedUnix ||
				f.CreatedUnix == e.subscription.CreatedUnix && activates(e.subscription, f) {
				e.subscription = f
			}
		case paidType, failedType:
			if !e.readInvoice(f) {
				return false
			}
		default:
			return false
		}
	}
	if e.subscription.EventID == "" || terminated && !terminal(e.subscription) {
		return false
	}
	for _, s := range snapshots {
		i, ok := e.invoices[s.Invoice]
		if ok && !sameTerm(s, i) {
			return false
		}
		// A snapshot is not a substitute for its invoice. Otherwise joins
		// can skip that invoice's payment and any adverse adjustments.
		if !terminated && s.Invoice != "" && !ok {
			return false
		}
		if s.StartUnix > e.subscription.StartUnix {
			return false
		}
	}
	if terminated {
		return true
	}
	// One unique invoice per start and strictly increasing boundaries
	// make a single linear walk sufficient. Require every observed invoice
	// to belong to this chain, even if its snapshot was never delivered.
	next := e.invoices[b.Invoice].StartUnix
	for range e.invoices {
		invoice, ok := e.invoices[periods[next]]
		if !ok || invoice.StartUnix != next {
			return false
		}
		next = invoice.EndUnix
	}
	return next == e.subscription.EndUnix
}

func (e *evidence) readInvoice(f Fact) bool {
	if f.Invoice == "" || f.Initial != (f.Invoice == e.checkout.Invoice) {
		return false
	}
	if f.Initial && (f.StartUnix > e.checkout.CreatedUnix || f.EndUnix <= e.checkout.CreatedUnix) {
		return false
	}
	if f.Type == paidType {
		if f.Status != "paid" || f.PaidUnix < f.StartUnix || f.PaidUnix < e.issued ||
			f.PaidUnix >= f.EndUnix || f.PaidUnix > f.CreatedUnix {
			return false
		}
		if paid, ok := e.paidAt[f.Invoice]; ok && paid != f.PaidUnix {
			return false
		}
		e.paidAt[f.Invoice] = f.PaidUnix
	} else if f.Status != "open" || f.PaidUnix != 0 {
		return false
	}

	// Check every second, even if a later snapshot has arrived first.
	at := instant{f.Invoice, f.CreatedUnix}
	if status, ok := e.invoiceStatus[at]; ok && status != f.Status {
		return false
	}
	e.invoiceStatus[at] = f.Status
	old, ok := e.invoices[f.Invoice]
	if ok && !sameTerm(old, f) {
		return false
	}
	if !ok || f.CreatedUnix > old.CreatedUnix {
		e.invoices[f.Invoice] = f
	}
	return true
}

// Resolve the joins before looking at refunds and disputes. Unrelated facts
// from the shared merchant cannot grant or revoke this organization's access.
func (e *evidence) readPayments(facts []Fact) bool {
	intents := make(map[string]string)
	for _, f := range facts {
		if (f.Type == checkoutType || f.Type == expiredType) && f.Session == e.checkout.Session && f != e.checkout {
			return false
		}
		if _, ok := e.invoices[f.Invoice]; !ok {
			continue
		}
		if f.Type != paymentType {
			if f.Subscription != e.checkout.Subscription {
				return false
			}
			continue
		}
		if !e.accept(f) || !e.offer(f) || f.Status != "paid" || f.PaymentIntent == "" {
			return false
		}
		if id, ok := e.links[f.Invoice]; ok && id != f.PaymentIntent {
			return false
		}
		e.links[f.Invoice] = f.PaymentIntent
		intents[f.PaymentIntent] = f.Invoice
	}
	disputes := make(map[string]Fact)
	disputeStatus := make(map[instant]string)
	refunds := make(map[string]Fact)
	for _, f := range facts {
		invoice, linked := intents[f.PaymentIntent]
		if !linked {
			continue
		}
		switch f.Type {
		case paymentType:
			if invoice != f.Invoice {
				return false
			}
		case "charge.dispute.created", "charge.dispute.closed":
			at := instant{f.Dispute, f.CreatedUnix}
			if status, ok := disputeStatus[at]; ok && status != f.Status {
				return false
			}
			disputeStatus[at] = f.Status
			if !e.accept(f) || !e.readDispute(disputes, f) {
				return false
			}
		case refundType:
			if !e.accept(f) || !e.readRefund(refunds, f) {
				return false
			}
		default:
			// An unrecognized observation against a linked payment needs
			// manual review.
			return false
		}
	}
	for _, f := range refunds {
		// Only a terminal subscription can close with its money returned.
		// Any partial refund, or a refund of a live one, needs review.
		if !terminal(e.subscription) || f.Refunded != f.Amount {
			return false
		}
	}
	for _, f := range disputes {
		if f.Disputed || f.Type != "charge.dispute.closed" || (f.Status != "won" && f.Status != "warning_closed") {
			return false
		}
	}
	return true
}

// Refunded is cumulative per charge. Keep the latest observation, and the
// larger one when the provider stamped two in the same second.
func (e *evidence) readRefund(refunds map[string]Fact, f Fact) bool {
	if f.Charge == "" || f.Amount != e.checkout.Amount || f.Refunded <= 0 || f.Refunded > f.Amount {
		return false
	}
	old, ok := refunds[f.PaymentIntent]
	if ok && old.Charge != f.Charge {
		return false
	}
	if !ok || f.CreatedUnix > old.CreatedUnix || f.CreatedUnix == old.CreatedUnix && f.Refunded > old.Refunded {
		refunds[f.PaymentIntent] = f
	}
	return true
}

func (e *evidence) readDispute(disputes map[string]Fact, f Fact) bool {
	if f.Dispute == "" || f.Charge == "" || f.Amount <= 0 || f.Amount > e.checkout.Amount {
		return false
	}
	won := f.Status == "won" || f.Status == "warning_closed"
	if f.Disputed == won || (f.Type == "charge.dispute.closed") != (won || f.Status == "lost") {
		return false
	}
	old, ok := disputes[f.Dispute]
	if ok && (old.PaymentIntent != f.PaymentIntent || old.Charge != f.Charge || old.Amount != f.Amount) {
		return false
	}
	if !ok || f.CreatedUnix > old.CreatedUnix {
		disputes[f.Dispute] = f
	}
	return true
}

func (e *evidence) state() string {
	s := e.subscription
	if terminal(s) {
		return Ended
	}
	// After the end, the cancellation could have been withdrawn or scheduled
	// for a later term. Wait for a terminal snapshot or a settled renewal.
	if !e.settled() || e.now < s.StartUnix || s.EndUnix <= e.now {
		return Review
	}
	return Active
}

// settled says that every observed term up to the last snapshot was paid.
func (e *evidence) settled() bool {
	s := e.subscription
	for _, i := range e.invoices {
		if i.StartUnix > s.StartUnix || i.Status != "paid" || e.links[i.Invoice] == "" {
			return false
		}
	}
	initial, current := e.invoices[e.checkout.Invoice], e.invoices[s.Invoice]
	return s.Status == "active" && initial.Initial && sameTerm(current, s) &&
		(current.Initial || current.StartUnix >= initial.EndUnix)
}
