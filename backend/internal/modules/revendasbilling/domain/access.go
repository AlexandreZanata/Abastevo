// Package domain owns the Revendas entitlement window and refund policy.
package domain

import "time"

const Price int64 = 7990

type Status struct {
	Active, Cancelling, CanManage bool
	State                         string
	Start, End                    time.Time
}

// Access requires both a provider contract and a verified paid period. Neither
// a successful redirect nor the Stripe subscription status can grant access.
func Access(state string, bound, cancelling bool, start, end time.Time, refunded int64, now time.Time) Status {
	s := Status{State: state, CanManage: bound, Cancelling: bound && cancelling, Start: start, End: end}
	switch state {
	case "active", "past_due", "cancelled":
		if !bound || start.IsZero() || now.Before(start) || !now.Before(end) {
			if state == "active" {
				s.State = "processing"
			}
		} else if refunded >= Price {
			if state != "cancelled" {
				s.State = "reversed"
			}
		} else if refunded >= 0 {
			s.Active = true
		}
	}
	return s
}
