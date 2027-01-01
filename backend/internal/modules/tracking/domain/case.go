package domain

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrCaseConflict = errors.New("tracking: alert case changed")

// An unclaimed event is revision one. Every later decision is appended,
// including an explicit escalation before changing a different owner.
type AlertCase struct {
	Revision      int64
	Status, Owner string
	Due           time.Time
}

type CaseAction struct {
	Revision int64
	Action   string
	Due      time.Time
	Note     string
}

func (s AlertCase) Apply(actor string, cmd CaseAction, now time.Time) (AlertCase, error) {
	if actor == "" || cmd.Revision < 1 || !utf8.ValidString(cmd.Note) || strings.TrimSpace(cmd.Note) != cmd.Note ||
		strings.IndexFunc(cmd.Note, unicode.IsControl) >= 0 || utf8.RuneCountInString(cmd.Note) > 280 {
		return AlertCase{}, ErrInvalid
	}
	if s.Revision != cmd.Revision {
		return AlertCase{}, ErrCaseConflict
	}
	deadline := cmd.Action == "CLAIM" || cmd.Action == "SET_DUE" || cmd.Action == "REOPEN"
	if deadline != (!cmd.Due.IsZero()) || deadline && (!cmd.Due.After(now) || cmd.Due.Year() > 9999) || cmd.Action != "CLAIM" && cmd.Note == "" {
		return AlertCase{}, ErrInvalid
	}
	switch cmd.Action {
	case "CLAIM":
		if s.Status != "OPEN" && s.Status != "ESCALATED" {
			return AlertCase{}, ErrCaseConflict
		}
		s.Status, s.Owner = "ASSIGNED", actor
	case "SET_DUE":
		if s.Owner != actor || s.Status != "ASSIGNED" || s.Due.Equal(cmd.Due) {
			return AlertCase{}, ErrCaseConflict
		}
	case "ESCALATE":
		if s.Status != "ASSIGNED" {
			return AlertCase{}, ErrCaseConflict
		}
		s.Status = "ESCALATED"
	case "RESOLVE":
		if s.Owner != actor || s.Status != "ASSIGNED" && s.Status != "ESCALATED" {
			return AlertCase{}, ErrCaseConflict
		}
		s.Status = "RESOLVED"
	case "REOPEN":
		if s.Status != "RESOLVED" {
			return AlertCase{}, ErrCaseConflict
		}
		s.Status, s.Owner = "ASSIGNED", actor
	default:
		return AlertCase{}, ErrInvalid
	}
	if deadline {
		s.Due = cmd.Due.UTC()
	}
	s.Revision++
	return s, nil
}
