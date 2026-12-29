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
)

type Action string

const (
	Sign     Action = "SIGN"
	Submit   Action = "SUBMIT"
	Lookup   Action = "LOOKUP"
	Escalate Action = "ESCALATE"
	Stop     Action = "STOP"
	Wait     Action = "WAIT"
)

const maxChecks = 3

var errInvalid = errors.New("dispatch: inconsistent state, lookup count or clock")

func valid(state State, checks int) bool {
	if checks < 0 || checks > maxChecks {
		return false
	}
	switch state {
	case Reserved, Signing, Signed, Sending, Rejected:
		return checks == 0
	case Checking:
		return checks > 0
	case Matched, Uncertain:
		return true
	case Review:
		return checks == maxChecks
	}
	return false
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
	case Matched, Rejected, Review:
		return Stop, nil
	}
	if now.Sub(at) < time.Minute<<checks {
		return Wait, nil
	}
	if state == Signing {
		return Sign, nil
	}
	if checks == maxChecks {
		return Escalate, nil
	}
	return Lookup, nil
}

// CanAppend checks an edge using the lookup count before the append.
// The caller enforces timing with Next and increments checks atomically
// with each Checking event. A lookup cannot establish a POST rejection.
func CanAppend(from, to State, checks int) bool {
	if !valid(from, checks) {
		return false
	}
	switch from {
	case Reserved:
		return to == Signing
	case Signing:
		return to == Signing || to == Signed
	case Signed:
		return to == Sending
	case Sending:
		return to == Matched || to == Rejected || to == Uncertain || to == Checking
	case Checking, Uncertain:
		switch to {
		case Matched, Uncertain:
			return from == Checking
		case Checking:
			return checks < maxChecks
		case Review:
			return checks == maxChecks
		}
	}
	return false
}
