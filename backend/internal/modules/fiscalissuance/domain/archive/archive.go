// Package archive decides how long a stored fiscal document stays and who may
// lift a legal hold. It never deletes: no term is a law until counsel confirms
// it (B-BR-FIS-252).
package archive

import (
	"errors"
	"time"
)

var (
	ErrInvalid = errors.New("fiscal archive: invalid value")
	// ErrStale refuses a hold command prepared against another revision.
	ErrStale = errors.New("fiscal archive: hold changed")
)

// Term is the retention setting in whole months. Zero means that nobody
// approved a term yet, so every document stays.
type Term int

const MaxTerm Term = 1200

func (t Term) Valid() bool { return t >= 0 && t <= MaxTerm }

type State string

const (
	// Held wins over every term.
	Held State = "HELD"
	// NoTerm keeps the document because no term was approved.
	NoTerm State = "NO_TERM"
	Kept   State = "KEPT"
	// TermEnded is information for a person. Nothing is removed because of it.
	TermEnded State = "TERM_ENDED"
)

type Retention struct {
	State State
	// Until is the last day of the term, empty without one.
	Until string
}

// Decide reports the retention of a document that starts on a calendar day.
// A month without that day rolls into the next one, so a term is never
// shorter than its months. An unknown date is refused, never treated as old.
func Decide(startsOn, today string, term Term, held bool) (Retention, error) {
	start, err := day(startsOn)
	if err != nil {
		return Retention{}, err
	}
	now, err := day(today)
	if err != nil || !term.Valid() {
		return Retention{}, ErrInvalid
	}
	out := Retention{State: NoTerm}
	if term > 0 {
		until := start.AddDate(0, int(term), 0)
		out = Retention{State: Kept, Until: until.Format(time.DateOnly)}
		if now.After(until) {
			out.State = TermEnded
		}
	}
	if held {
		out.State = Held
	}
	return out, nil
}

func day(raw string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, raw)
	if err != nil || t.Format(time.DateOnly) != raw {
		return time.Time{}, ErrInvalid
	}
	return t, nil
}

type Action string

const (
	Place   Action = "PLACE"
	Release Action = "RELEASE"
)

// Reason is a closed list, so that a hold never stores names or case numbers.
type Reason string

func (r Reason) Valid() bool {
	switch r {
	case "TAX_AUDIT", "LITIGATION", "INTERNAL_REVIEW":
		return true
	}
	return false
}

// HeldAt reads the revision of a document. Holds alternate from a first PLACE.
func HeldAt(revision int) bool { return revision%2 == 1 }

// Next checks one command against the current revision and returns the new one.
func Next(current, expected int, action Action, reason Reason) (int, error) {
	if current < 0 || expected < 0 || !reason.Valid() || action != Place && action != Release {
		return 0, ErrInvalid
	}
	if current != expected || HeldAt(current) == (action == Place) {
		return 0, ErrStale
	}
	return current + 1, nil
}
