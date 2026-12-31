package domain

import (
	"errors"
	"testing"
	"time"
)

func TestCaseClaimIsExclusiveAndHistoryIsPreserved(t *testing.T) {
	now := time.Unix(1_860_000_000, 0).UTC()
	future := now.Add(time.Hour)
	state := AlertCase{Revision: 1, Status: "OPEN"}
	claim := CaseAction{Revision: 1, Action: "CLAIM", Due: future}
	active, err := state.Apply("one", claim, now)
	if err != nil || active.Owner != "one" || active.Revision != 2 || active.Status != "ASSIGNED" {
		t.Fatal(err)
	}
	if _, err := active.Apply("two", claim, now); !errors.Is(err, ErrCaseConflict) {
		t.Fatal("stale claim", err)
	}
	if _, err := active.Apply("two", CaseAction{Revision: 2, Action: "RESOLVE", Note: "done"}, now); !errors.Is(err, ErrCaseConflict) {
		t.Fatal("non-owner resolved")
	}
	escalated, err := active.Apply("two", CaseAction{Revision: 2, Action: "ESCALATE", Note: "waiting"}, now.Add(2*time.Hour))
	if err != nil || escalated.Status != "ESCALATED" {
		t.Fatal(err)
	}
	taken, err := escalated.Apply("two", CaseAction{Revision: 3, Action: "CLAIM", Due: future}, now)
	if err != nil || taken.Owner != "two" {
		t.Fatal(err)
	}
	closed, err := taken.Apply("two", CaseAction{Revision: 4, Action: "RESOLVE", Note: "done"}, now)
	if err != nil || closed.Status != "RESOLVED" {
		t.Fatal(err)
	}
	reopened, err := closed.Apply("one", CaseAction{Revision: 5, Action: "REOPEN", Note: "new evidence", Due: future}, now)
	if err != nil || reopened.Owner != "one" || reopened.Status != "ASSIGNED" || closed.Status != "RESOLVED" || closed.Owner != "two" {
		t.Fatal(err)
	}
	for _, cmd := range []CaseAction{{1, "CLAIM", now, ""}, {1, "CLAIM", future, "bad\nline"}, {1, "ESCALATE", time.Time{}, ""}, {1, "OTHER", future, "test"}} {
		if _, err := state.Apply("one", cmd, now); err == nil {
			t.Fatal("invalid command accepted")
		}
	}
}
