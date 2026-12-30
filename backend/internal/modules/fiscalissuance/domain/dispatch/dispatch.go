// Package dispatch determines the next action for a durable restricted
// DPS attempt. Decisions never perform I/O or advance the persisted state.
package dispatch

import (
	"errors"
	"time"
)

type State string

const (
	Reserved  State = "RESERVED"
	Signing   State = "SIGNING"
	Signed    State = "SIGNED"
	Sending   State = "SENDING"
	Checking  State = "CHECKING"
	Uncertain State = "UNCERTAIN"
	Matched   State = "MATCHED"
	Rejected  State = "REJECTED"
	Review    State = "REVIEW"
	Abandoned State = "ABANDONED"
)

// Closed reports a stage without a successor. Review stays open.
func (s State) Closed() bool { return s == Matched || s == Rejected || s == Abandoned }

// Sent reports that the single submission was already committed. Only such an
// attempt has a lookup to finish, and nothing here can send it again.
func (s State) Sent() bool {
	switch s {
	case Sending, Checking, Uncertain, Matched, Rejected, Review:
		return true
	}
	return false
}

type Action string

const (
	Sign     Action = "SIGN"
	Submit   Action = "SUBMIT"
	Lookup   Action = "LOOKUP"
	Escalate Action = "ESCALATE"
	Stop     Action = "STOP"
	Wait     Action = "WAIT"
)

// The worker decides three lookups alone. An operator can add three more,
// one audited command at a time (B-BR-FIS-122).
const (
	maxChecks = 3
	maxTotal  = 6
)

var errInvalid = errors.New("dispatch: inconsistent state, lookup count or clock")

func valid(state State, checks int) bool {
	if checks < 0 || checks > maxTotal {
		return false
	}
	switch state {
	case Reserved, Signing, Signed, Sending, Rejected, Abandoned:
		return checks == 0
	case Checking:
		return checks > 0
	case Matched, Uncertain:
		return true
	case Review:
		return checks >= maxChecks
	}
	return false
}

// Delay is the minimum wait after the last step. Reopened lookups keep the
// longest automatic interval.
func Delay(checks int) time.Duration {
	return time.Minute << max(0, min(checks, maxChecks))
}

// Next evaluates the last persisted event at the current database time.
// A Sign action requires a fresh Signing lease before invoking the signer.
// The store checks mandate expiry and fences the result by lease revision.
// Persist Sending before the single POST and Checking before each lookup.
// A lost reply or crash consumes the corresponding intent.
func Next(state State, checks int, at, now time.Time) (Action, error) {
	// Compare wall-clock instants even when a caller supplies a monotonic clock.
	at, now = at.UTC(), now.UTC()
	if !valid(state, checks) || !at.After(time.Unix(0, 0)) || now.Before(at) {
		return "", errInvalid
	}
	switch state {
	case Reserved:
		return Sign, nil
	case Signed:
		return Submit, nil
	case Matched, Rejected, Review, Abandoned:
		return Stop, nil
	}
	if now.Sub(at) < Delay(checks) {
		return Wait, nil
	}
	if state == Signing {
		return Sign, nil
	}
	if checks >= maxChecks {
		return Escalate, nil
	}
	return Lookup, nil
}

// CanAppend checks an edge using the lookup count before the append.
// The caller enforces timing with Next and increments checks atomically
// with each Checking event. A lookup cannot establish a POST rejection.
// Next never selects Abandoned or the edge out of Review: both need an
// audited operator command.
func CanAppend(from, to State, checks int) bool {
	if !valid(from, checks) {
		return false
	}
	switch from {
	case Reserved:
		return to == Signing || to == Abandoned
	case Signing:
		return to == Signing || to == Signed || to == Abandoned
	case Signed:
		return to == Sending || to == Abandoned
	case Sending:
		return to == Matched || to == Rejected || to == Uncertain || to == Checking
	case Checking, Uncertain:
		switch to {
		case Matched, Uncertain:
			return from == Checking
		case Checking:
			return checks < maxChecks
		case Review:
			return checks >= maxChecks
		}
	case Review:
		return to == Checking && checks < maxTotal
	}
	return false
}
