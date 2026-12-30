package domain

import (
	"testing"
	"time"
)

func TestPaidTerm(t *testing.T) {
	now := time.Unix(100, 0)
	for _, c := range []struct {
		state    string
		offset   int64
		reversal bool
		ok       bool
	}{
		{"processing", 0, false, false}, {"active", 0, false, true}, {"active", 0, true, false}, {"active", 60, false, false},
		{"active", -1, false, false}, {"cancelled", 0, false, true}, {"past_due", 0, false, true}, {"", 0, false, false},
	} {
		if Covered(c.state, now, now.Add(time.Minute), c.reversal, now.Add(time.Duration(c.offset)*time.Second)) != c.ok {
			t.Errorf("%+v", c)
		}
	}
}
func TestFree(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	if Renews(now.In(time.FixedZone("east", 3600))) != now.Add(time.Second) {
		t.Fatal("UTC rollover")
	}
	var history [][]byte
	for i := 0; i < FreeLimit; i++ {
		history = append(history, Query("/compare", []byte{byte(i)}))
	}
	if err := Admit(false, history, history[1]); err != nil {
		t.Fatal(err)
	}
	if err := Admit(false, history, Query("/opportunities", []byte{1})); err != ErrQuota {
		t.Fatal("other route bypass")
	}
	if err := Admit(true, history, Query("/opportunities", []byte{1})); err != nil {
		t.Fatal(err)
	}
}
