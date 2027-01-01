package dispatch

import (
	"testing"
	"time"
)

// B-BR-FIS-120. Only an attempt without a send can be given up, for good.
func TestAbandonOnlyBeforeSending(t *testing.T) {
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for _, from := range []State{Reserved, Signing, Signed} {
		if !CanAppend(from, Abandoned, 0) {
			t.Errorf("%s cannot be abandoned", from)
		}
	}
	for checks := range 8 {
		for _, from := range []State{Sending, Checking, Uncertain, Matched, Rejected, Review, Abandoned} {
			if CanAppend(from, Abandoned, checks) {
				t.Errorf("%s at %d can hide a possible send", from, checks)
			}
		}
	}
	if got, err := Next(Abandoned, 0, at, at.Add(time.Hour)); err != nil || got != Stop {
		t.Fatal("abandoned work must stop", got, err)
	}
	for _, to := range []State{Reserved, Signing, Signed, Sending, Checking, Matched, Rejected, Review} {
		if CanAppend(Abandoned, to, 0) {
			t.Errorf("abandoned attempt continued as %s", to)
		}
	}
}

// B-BR-FIS-122. Three reopened lookups at most, each back to review.
func TestReviewReopensOnlyBoundedLookups(t *testing.T) {
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for checks := 3; checks <= 6; checks++ {
		if got, err := Next(Review, checks, at, at.Add(24*time.Hour)); err != nil || got != Stop {
			t.Fatal("review restarted by itself", checks)
		}
		for _, to := range []State{Reserved, Signing, Signed, Sending, Uncertain, Matched, Rejected, Abandoned, Review} {
			if CanAppend(Review, to, checks) {
				t.Errorf("review at %d leads to %s", checks, to)
			}
		}
		if CanAppend(Review, Checking, checks) != (checks < 6) {
			t.Errorf("wrong reopen budget at %d", checks)
		}
		for _, from := range []State{Checking, Uncertain} {
			if CanAppend(from, Checking, checks) || !CanAppend(from, Review, checks) {
				t.Errorf("%s at %d must wait for an operator", from, checks)
			}
			if got, err := Next(from, checks, at, at.Add(8*time.Minute-1)); err != nil || got != Wait {
				t.Errorf("%s at %d did not wait", from, checks)
			}
			if got, err := Next(from, checks, at, at.Add(8*time.Minute)); err != nil || got != Escalate {
				t.Errorf("%s at %d did not return to review", from, checks)
			}
		}
	}
	if _, err := Next(Review, 7, at, at); err == nil {
		t.Fatal("unbounded review")
	}
}

func TestOpenStages(t *testing.T) {
	for _, s := range []State{Reserved, Signing, Signed, Sending, Checking, Uncertain, Review} {
		if s.Closed() {
			t.Errorf("%s is still open", s)
		}
	}
	for _, s := range []State{Matched, Rejected, Abandoned} {
		if !s.Closed() {
			t.Errorf("%s is final", s)
		}
	}
}

// B-BR-FIS-243. Only a committed submission leaves something to look up, and
// no stage reached after it leads back to signing or sending.
func TestSentStages(t *testing.T) {
	all := []State{Reserved, Signing, Signed, Sending, Checking, Uncertain, Matched, Rejected, Review, Abandoned, "UNKNOWN", ""}
	for _, s := range all {
		want := s == Sending || s == Checking || s == Uncertain || s == Matched || s == Rejected || s == Review
		if s.Sent() != want {
			t.Error("unexpected sent stage", s)
		}
		if !s.Sent() {
			continue
		}
		for checks := range maxTotal + 1 {
			for _, to := range []State{Reserved, Signing, Signed, Sending, Abandoned} {
				if CanAppend(s, to, checks) {
					t.Error("sent attempt can return to", to)
				}
			}
			now := time.Unix(1_900_000_000, 0)
			if a, err := Next(s, checks, now.Add(-time.Hour), now); err == nil && (a == Sign || a == Submit) {
				t.Error("sent attempt selects", a)
			}
		}
	}
}
