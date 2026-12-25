package http

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestOnlyOneWellFormedRangeIsAnswered(t *testing.T) {
	const size = 100
	for asked, want := range map[string]struct {
		start, length int64
		partial, ok   bool
	}{
		"":                            {0, size, false, true},
		"bytes=0-":                    {0, size, true, true},
		"bytes=4-11":                  {4, 8, true, true},
		"bytes=99-99":                 {99, 1, true, true},
		"bytes=90-1000":               {90, 10, true, true},
		"bytes=-4":                    {96, 4, true, true},
		"bytes=-1000":                 {0, size, true, true},
		"bytes=100-":                  {0, 0, false, false},
		"bytes=-0":                    {0, 0, false, false},
		"bytes=9-2":                   {0, size, false, true},
		"bytes=1-2,4-5":               {0, size, false, true},
		"bytes=+1-2":                  {0, size, false, true},
		"bytes=1--2":                  {0, size, false, true},
		"bytes=-":                     {0, size, false, true},
		"bytes=a-b":                   {0, size, false, true},
		"items=1-2":                   {0, size, false, true},
		"bytes=99999999999999999999-": {0, size, false, true},
	} {
		header := http.Header{}
		header.Set("Range", asked)
		start, length, partial, ok := byteRange(header, size)
		if start != want.start || length != want.length || partial != want.partial || ok != want.ok {
			t.Errorf("%q: %d %d %t %t", asked, start, length, partial, ok)
		}
	}
	conditional := http.Header{"Range": {"bytes=4-11"}, "If-Range": {`"x"`}}
	if start, length, partial, ok := byteRange(conditional, size); start != 0 || length != size || partial || !ok {
		t.Errorf("conditional: %d %d %t %t", start, length, partial, ok)
	}
}

func TestNoSenderTakesMoreThanItsShare(t *testing.T) {
	l := newLane(2, 3, 5)
	taken := func(account, address string) func() {
		t.Helper()
		release, ok := l.take(context.Background(), account, address)
		if !ok {
			t.Fatalf("%s from %s refused", account, address)
		}
		return release
	}
	refused := func(account, address string) {
		t.Helper()
		started := time.Now()
		if _, ok := l.take(context.Background(), account, address); ok {
			t.Fatalf("%s from %s accepted", account, address)
		}
		if waited := time.Since(started); waited > time.Second {
			t.Errorf("a holder over its share waited %s", waited)
		}
	}
	first := taken("a", "one")
	taken("a", "two")
	refused("a", "three")
	taken("b", "one")
	taken("b", "one")
	// The address has its share, whichever account asks.
	refused("c", "one")
	// Without a trusted address only the account is counted.
	taken("c", "")
	first()
	// What was refused holds nothing: the account and the address have room.
	taken("c", "one")
	if len(l.accounts.held) != 3 || l.addresses.held["one"] != 3 {
		t.Errorf("held %v %v", l.accounts.held, l.addresses.held)
	}
}

func TestSharesAreForgottenOnceReleased(t *testing.T) {
	l := newLane(1, 1, 1)
	release, ok := l.take(context.Background(), "a", "one")
	if !ok {
		t.Fatal("refused")
	}
	// The one place is taken: another sender waits, gives up and holds nothing.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := l.take(ctx, "b", "two"); ok {
		t.Fatal("a second sender took the only place")
	}
	release()
	if len(l.accounts.held)+len(l.addresses.held)+len(l.all) != 0 {
		t.Errorf("left %v %v %d", l.accounts.held, l.addresses.held, len(l.all))
	}
}
