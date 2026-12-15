package domain

import (
	"errors"
	"testing"
	"time"
)

func TestConsentIsAnExactTwoHourWindow(t *testing.T) {
	at := time.Date(2026, 12, 14, 18, 30, 0, 0, time.UTC)
	if !ValidScope("FUEL_CARD_IMPORT", 120) || ValidScope("LOCATION", 120) || ValidScope("DOCUMENT", 120) || ValidScope("FUEL_CARD_IMPORT", 121) {
		t.Fatal("scope")
	}
	head := Consent{State: Requested, Revision: 1, ExpiresAt: at.Add(Window)}
	approved, err := head.Decide(Approve, 1, at, true)
	if err != nil || approved.State != Approved || !approved.ExpiresAt.Equal(at.Add(2*time.Hour)) {
		t.Fatal("approval")
	}
	for _, tc := range []struct {
		same, live bool
		now        time.Time
		allowed    bool
	}{
		{true, true, at, true}, {true, true, approved.ExpiresAt.Add(-time.Nanosecond), true},
		{true, true, approved.ExpiresAt, false}, {false, true, at, false}, {true, false, at, false},
	} {
		if approved.Permits(tc.now, tc.same, tc.live) != tc.allowed {
			t.Fatal("window or authority")
		}
	}
	if head.Permits(at, true, true) {
		t.Fatal("pending read")
	}
	if _, err := head.Decide(Approve, 1, at, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("no batch")
	}
	if _, err := head.Decide(Approve, 1, head.ExpiresAt, true); !errors.Is(err, ErrConflict) {
		t.Fatal("expired request")
	}
	if _, err := approved.Decide(End, 1, at, false); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision")
	}
	for _, state := range []State{Approved, Active} {
		approved.State = state
		ended, err := approved.Decide(End, 2, at, false)
		if err != nil || ended.State != Ended || ended.Permits(at, true, true) {
			t.Fatal("end")
		}
	}
	denied, err := head.Decide(Deny, 1, at, false)
	if err != nil || denied.State != Denied || denied.Permits(at, true, true) {
		t.Fatal("denial")
	}
	if _, err := denied.Decide(Approve, 2, at, true); !errors.Is(err, ErrConflict) {
		t.Fatal("deny is terminal")
	}
}
