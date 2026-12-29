package settlement

// expired accepts only a signed expiry of this exact reservation, after all
// sessions opened inside its window have had time to expire. Any other
// evidence, including an unmatched payment, needs reconciliation.
func expired(now, issued int64, ref, plan string, amount int64, facts []Fact) bool {
	if now-issued < AbandonAfterSeconds {
		return false
	}
	found := false
	for _, f := range facts {
		if f.Type != expiredType {
			return false
		}
		found = found || f.Valid && f.EventID != "" && f.Session != "" && f.ClientReference == ref && f.Plan == plan &&
			f.Amount == amount && f.Status == "expired" && f.CreatedUnix >= issued && f.CreatedUnix <= now &&
			f.Subscription == "" && f.Invoice == "" && f.PaymentIntent == ""
	}
	return found
}

// Released says whether an audited operator resolution at that second closes
// the reservation. The resolution cannot hide any provider evidence, not
// even one that arrives later.
func Released(now, issued, resolved int64, facts []Fact) bool {
	if resolved-issued < AbandonAfterSeconds || resolved > now {
		return false
	}
	for _, f := range facts {
		if f.Type != expiredType {
			return false
		}
	}
	return true
}

// renewalGrace returns the paid term that has just ended, while its renewal
// evidence is incomplete but consistent. It sets the renewal facts aside,
// applies every ordinary check to the rest and refuses adverse evidence.
func renewalGrace(now, issued int64, bound Fact, facts []Fact) (int64, int64, bool) {
	var end int64
	for _, f := range facts {
		if f.Type == paidType && f.Subscription == bound.Subscription && f.EndUnix <= now {
			end = max(end, f.EndUnix)
		}
	}
	if end == 0 || now-end >= RenewalGraceSeconds {
		return 0, 0, false
	}
	var next Fact
	for _, f := range facts {
		if f.Subscription == bound.Subscription && f.StartUnix >= end {
			next = f
			break
		}
	}
	var prior, renewal []Fact
	for _, f := range facts {
		if f.Subscription == bound.Subscription && f.StartUnix >= end || next.Invoice != "" && f.Invoice == next.Invoice {
			renewal = append(renewal, f)
		} else {
			prior = append(prior, f)
		}
	}
	e, ok := read(now, issued, bound, prior)
	s := e.subscription
	if !ok || !e.settled() || s.EndUnix != end || s.Cancelling || e.adverse(s) {
		return 0, 0, false
	}
	intent := ""
	for _, f := range renewal {
		if !e.accept(f) || !e.offer(f) || !e.renews(f, next, &intent) {
			return 0, 0, false
		}
	}
	for _, f := range prior {
		if intent != "" && f.PaymentIntent == intent {
			return 0, 0, false
		}
	}
	return s.StartUnix, s.EndUnix, true
}

// adverse finds a failed charge or any dispute of one paid term. A refund
// already failed the ordinary checks of a live subscription.
func (e *evidence) adverse(term Fact) bool {
	for _, f := range e.seen {
		if f.Type == failedType && f.Invoice == term.Invoice || f.Dispute != "" && f.PaymentIntent == e.links[term.Invoice] {
			return true
		}
	}
	return false
}

func (e *evidence) renews(f, next Fact, intent *string) bool {
	if f.Type == paymentType {
		if f.Status != "paid" || f.PaymentIntent == "" || *intent != "" && *intent != f.PaymentIntent {
			return false
		}
		*intent = f.PaymentIntent
		return true
	}
	s := e.subscription
	if f.Subscription != s.Subscription || f.Customer != s.Customer || f.Invoice == "" || !sameTerm(f, next) ||
		f.StartUnix != s.EndUnix || f.EndUnix <= e.now || f.EndUnix-f.StartUnix > 32*86400 || f.CreatedUnix < f.StartUnix {
		return false
	}
	if _, known := e.invoices[f.Invoice]; known {
		return false
	}
	switch f.Type {
	case "customer.subscription.created", "customer.subscription.updated":
		return f.Status == "active" && !f.Cancelling && f.CreatedUnix >= s.CreatedUnix
	case paidType:
		return f.Status == "paid" && !f.Initial && f.PaidUnix >= f.StartUnix && f.PaidUnix <= f.CreatedUnix
	}
	return false
}

// Renews says whether the provider may still charge for this reservation.
// Only a closed attempt or a signed cancellation in the latest snapshot says
// no. Missing, invalid or contradictory evidence says yes.
func Renews(state, ref string, facts []Fact) bool {
	if state == Ended || state == Abandoned {
		return false
	}
	subscription := ""
	for _, f := range facts {
		if f.Type == checkoutType && f.ClientReference == ref {
			if subscription != "" || f.Subscription == "" {
				return true
			}
			subscription = f.Subscription
		}
	}
	if subscription == "" {
		return true
	}
	var latest int64
	cancelled := false
	for _, f := range facts {
		if f.Subscription != subscription {
			continue
		}
		if !f.Valid {
			return true
		}
		switch f.Type {
		case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
			scheduled := f.Cancelling || terminal(f)
			if f.CreatedUnix > latest {
				latest, cancelled = f.CreatedUnix, scheduled
			} else if f.CreatedUnix == latest {
				cancelled = cancelled && scheduled
			}
		}
	}
	return !cancelled
}
