package dispatch

import (
	"math"
	"slices"
	"testing"
	"time"
)

// B-BR-FIS-035. An intent consumes its attempt even if the worker crashes
// before delivery. Only the initial submission can establish a rejection.
func TestDispatchStateAndTransitionMatrix(t *testing.T) {
	type point struct {
		state  State
		checks int
	}
	type rule struct {
		due        Action
		successors []State
	}
	want := map[point]rule{
		{Reserved, 0}:  {Sign, []State{Signing, Abandoned}},
		{Signing, 0}:   {Sign, []State{Signing, Signed, Abandoned}},
		{Signed, 0}:    {Submit, []State{Sending, Abandoned}},
		{Sending, 0}:   {Lookup, []State{Matched, Rejected, Uncertain, Checking}},
		{Checking, 1}:  {Lookup, []State{Matched, Uncertain, Checking}},
		{Checking, 2}:  {Lookup, []State{Matched, Uncertain, Checking}},
		{Checking, 3}:  {Escalate, []State{Matched, Uncertain, Review}},
		{Uncertain, 0}: {Lookup, []State{Checking}},
		{Uncertain, 1}: {Lookup, []State{Checking}},
		{Uncertain, 2}: {Lookup, []State{Checking}},
		{Uncertain, 3}: {Escalate, []State{Review}},
		{Matched, 0}:   {Stop, nil},
		{Matched, 1}:   {Stop, nil},
		{Matched, 2}:   {Stop, nil},
		{Matched, 3}:   {Stop, nil},
		{Rejected, 0}:  {Stop, nil},
		{Review, 3}:    {Stop, []State{Checking}},
		{Abandoned, 0}: {Stop, nil},
		// Lookups 4 to 6 exist only after an operator reopens the review.
		{Checking, 4}:  {Escalate, []State{Matched, Uncertain, Review}},
		{Checking, 5}:  {Escalate, []State{Matched, Uncertain, Review}},
		{Checking, 6}:  {Escalate, []State{Matched, Uncertain, Review}},
		{Uncertain, 4}: {Escalate, []State{Review}},
		{Uncertain, 5}: {Escalate, []State{Review}},
		{Uncertain, 6}: {Escalate, []State{Review}},
		{Matched, 4}:   {Stop, nil},
		{Matched, 5}:   {Stop, nil},
		{Matched, 6}:   {Stop, nil},
		{Review, 4}:    {Stop, []State{Checking}},
		{Review, 5}:    {Stop, []State{Checking}},
		{Review, 6}:    {Stop, nil},
	}
	states := []State{"", "unknown", "signed", Reserved, Signing, Signed, Sending, Checking, Uncertain, Matched, Rejected, Review, Abandoned}
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	for _, from := range states {
		for _, checks := range []int{math.MinInt, -1, 0, 1, 2, 3, 4, 5, 6, 7, math.MaxInt} {
			r, ok := want[point{from, checks}]
			got, err := Next(from, checks, at, at.Add(24*time.Hour))
			if (err == nil) != ok || got != r.due {
				t.Errorf("Next(%q,%d) = %q, %v; want %q, valid=%t", from, checks, got, err, r.due, ok)
			}
			for _, to := range states {
				if CanAppend(from, to, checks) != slices.Contains(r.successors, to) {
					t.Errorf("unexpected edge decision %q -> %q at count %d", from, to, checks)
				}
			}
		}
	}
}

func TestDispatchWaitsFromLastPersistedIntentOrObservation(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 59, 59, 123456000, time.UTC)
	for _, tc := range []struct {
		state           State
		checks, minutes int
		due             Action
	}{
		{Signing, 0, 1, Sign},
		{Sending, 0, 1, Lookup},
		{Uncertain, 0, 1, Lookup},
		{Checking, 1, 2, Lookup},
		{Uncertain, 1, 2, Lookup},
		{Checking, 2, 4, Lookup},
		{Uncertain, 2, 4, Lookup},
		{Checking, 3, 8, Escalate},
		{Uncertain, 3, 8, Escalate},
	} {
		due := time.Duration(tc.minutes) * time.Minute
		for elapsed, want := range map[time.Duration]Action{0: Wait, due - time.Nanosecond: Wait, due: tc.due, due + time.Second: tc.due} {
			now := at.Add(elapsed).In(time.FixedZone("MT", -4*60*60))
			if got, err := Next(tc.state, tc.checks, at, now); err != nil || got != want {
				t.Errorf("Next(%q,%d) after %v = %q, %v; want %q", tc.state, tc.checks, elapsed, got, err, want)
			}
		}
	}
}

func TestDispatchRejectsInvalidClocksEvenWhenNoWaitIsRequired(t *testing.T) {
	at := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		state     State
		checks    int
		immediate Action
	}{
		{Reserved, 0, Sign}, {Signing, 0, Wait}, {Signed, 0, Submit}, {Sending, 0, Wait}, {Checking, 1, Wait},
		{Uncertain, 2, Wait}, {Matched, 0, Stop}, {Rejected, 0, Stop}, {Review, 3, Stop},
	} {
		if got, err := Next(tc.state, tc.checks, at, at); err != nil || got != tc.immediate {
			t.Errorf("%q at equal timestamps = %q, %v", tc.state, got, err)
		}
		for _, pair := range [][2]time.Time{
			{{}, at}, {time.Unix(-1, 0), at}, {time.Unix(0, 0), at},
			{at, {}}, {at, time.Unix(0, 0)}, {at, at.Add(-time.Nanosecond)},
		} {
			if got, err := Next(tc.state, tc.checks, pair[0], pair[1]); err == nil || got != "" {
				t.Errorf("invalid clock selected action %q for %q", got, tc.state)
			}
		}
	}
}

func TestDispatchSigningLeaseRestartsOnRecovery(t *testing.T) {
	at := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	if !CanAppend(Reserved, Signing, 0) || CanAppend(Reserved, Signed, 0) {
		t.Fatal("a signer must hold a persisted lease")
	}
	recovered := at.Add(time.Minute)
	if action, err := Next(Signing, 0, at, recovered); err != nil || action != Sign || !CanAppend(Signing, Signing, 0) {
		t.Fatal("expired lease must be replaceable without consuming a lookup")
	}
	if action, err := Next(Signing, 0, recovered, recovered.Add(time.Second)); err != nil || action != Wait {
		t.Fatal("replacement must reset the waiting period")
	}
	if !CanAppend(Signing, Signed, 0) || CanAppend(Signing, Sending, 0) {
		t.Fatal("only the verified signed artifact permits submission")
	}
}

func TestDispatchLostRepliesNeverReopenSubmit(t *testing.T) {
	state, checks, at := Signed, 0, time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	for _, step := range []struct {
		delay  time.Duration
		action Action
		intent State
	}{
		{0, Submit, Sending}, // Crash after persisting the only POST intent.
		{time.Minute, Lookup, Checking},
		{2 * time.Minute, Lookup, Checking}, // Lost the first lookup response.
		{4 * time.Minute, Lookup, Checking},
		{8 * time.Minute, Escalate, Review},
	} {
		now := at.Add(step.delay)
		action, err := Next(state, checks, at, now)
		if err != nil || action != step.action || !CanAppend(state, step.intent, checks) {
			t.Fatalf("invalid recovery from %q after %d lookups: %q, %v", state, checks, action, err)
		}
		if step.intent == Checking {
			checks++
		}
		state, at = step.intent, now
	}
	if got, err := Next(state, checks, at, at.Add(30*24*time.Hour)); err != nil || got != Stop || checks != 3 {
		t.Fatal("manual review must end automatic work")
	}
}
