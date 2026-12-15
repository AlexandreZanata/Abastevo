// Package domain owns company consent for a single import exception review.
package domain

import (
	"errors"
	"time"
)

const Category = "FUEL_CARD_IMPORT"
const Window = 2 * time.Hour

var (
	ErrInvalid  = errors.New("support: invalid scope or decision")
	ErrConflict = errors.New("support: stale revision or closed window")
	ErrDenied   = errors.New("support: operator or consent unavailable")
)

type State string

const (
	Requested State = "REQUESTED"
	Approved  State = "APPROVED"
	Active    State = "ACTIVE"
	Denied    State = "DENIED"
	Ended     State = "ENDED"
	Expired   State = "EXPIRED"
)

type Decision string

const (
	Approve Decision = "APPROVE"
	Deny    Decision = "DENY"
	End     Decision = "END"
)

type Consent struct {
	State     State
	Revision  int64
	ExpiresAt time.Time
}

func ValidScope(category string, minutes int) bool {
	return category == Category && minutes == int(Window/time.Minute)
}
func (c Consent) At(now time.Time) State {
	if c.State == Denied || c.State == Ended {
		return c.State
	}
	if now.IsZero() || !now.Before(c.ExpiresAt) {
		return Expired
	}
	return c.State
}
func (c Consent) Permits(now time.Time, sameBinding, live bool) bool {
	state := c.At(now)
	return sameBinding && live && c.Revision == 2 && (state == Active || state == Approved)
}
func (c Consent) Decide(d Decision, revision int64, now time.Time, hasBatch bool) (Consent, error) {
	if revision != c.Revision || c.At(now) == Expired {
		return Consent{}, ErrConflict
	}
	if (d == Approve) != hasBatch {
		return Consent{}, ErrInvalid
	}
	switch d {
	case Approve, Deny:
		if c.State != Requested || revision != 1 {
			return Consent{}, ErrConflict
		}
		if d == Approve {
			c.State = Approved
			c.ExpiresAt = now.Add(Window)
		} else {
			c.State = Denied
		}
	case End:
		if (c.State != Approved && c.State != Active) || revision != 2 {
			return Consent{}, ErrConflict
		}
		c.State = Ended
	default:
		return Consent{}, ErrInvalid
	}
	c.Revision++
	return c, nil
}
