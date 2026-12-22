package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// B-BR-A02: a wrong guess costs an attempt on every live code of the
// address, so asking for more codes never buys more guesses per code.
func TestWrongGuessSpendsEveryLiveCode(t *testing.T) {
	svc, clock := guessService()
	const address = "guess-many@example.invalid"
	for range domain.MaxCodesPerAddressPerHour {
		request(t, svc, address)
		clock.advance(domain.ResendCooldownSeconds * time.Second)
	}
	for i := range domain.CodeMaxAttempts {
		if _, err := svc.RecoverKey(t.Context(), address, "000000"); !errors.Is(err, domain.ErrCodeUnknown) {
			t.Fatalf("wrong guess %d: %v", i, err)
		}
	}
	for _, code := range []string{"482916", "111111", "444444"} {
		if _, err := svc.RecoverKey(t.Context(), address, code); !errors.Is(err, domain.ErrCodeAttemptsExhausted) {
			t.Fatalf("code %s still open after %d wrong guesses: %v", code, domain.CodeMaxAttempts, err)
		}
	}
}

// Below the bound every live code still works, including one whose message
// arrived after a newer one was requested.
func TestOlderLiveCodeStillWorksAfterMistakes(t *testing.T) {
	svc, clock := guessService()
	const address = "late-mail@example.invalid"
	request(t, svc, address)
	clock.advance(domain.ResendCooldownSeconds * time.Second)
	request(t, svc, address)
	for range domain.CodeMaxAttempts - 1 {
		if _, err := svc.RecoverKey(t.Context(), address, "000000"); !errors.Is(err, domain.ErrCodeUnknown) {
			t.Fatal(err)
		}
	}
	// The proof is accepted; the address has no account in this fixture.
	if _, err := svc.RecoverKey(t.Context(), address, "482916"); !errors.Is(err, domain.ErrRecoveryNoAccount) {
		t.Fatalf("older live code refused: %v", err)
	}
}

// The address budget covers every code of the window. While it is spent the
// answer is the generic one for right and wrong codes alike, wrong guesses
// add nothing to the wait, and the owner is served again when it ends.
func TestAddressGuessBudgetIsBoundedAndReopens(t *testing.T) {
	svc, clock := guessService()
	svc.CodeGen = counterCode()
	const address = "victim@example.invalid"
	next := 0
	issue := func() string {
		request(t, svc, address)
		next++
		return fmt.Sprintf("%06d", next)
	}
	start := clock.NowUnix()
	guesses := 0
	for range domain.MaxFailedCodeChecks/domain.CodeMaxAttempts + 1 {
		issue()
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				if _, err := svc.RecoverKey(t.Context(), address, "999999"); !errors.Is(err, domain.ErrCodeUnknown) {
					t.Errorf("parallel wrong guess: %v", err)
				}
			})
			guesses++
		}
		wg.Wait()
		clock.advance(12 * time.Minute)
	}
	if got := failedChecks(svc, address); got != domain.MaxFailedCodeChecks {
		t.Fatalf("%d guesses tested %d codes, want exactly the budget %d", guesses, got, domain.MaxFailedCodeChecks)
	}
	clock.advance(time.Hour)
	locked := issue()
	if _, err := svc.RecoverKey(t.Context(), address, locked); !errors.Is(err, domain.ErrCodeUnknown) {
		t.Fatalf("right code while the budget is spent must read like a wrong one: %v", err)
	}
	if got := failedChecks(svc, address); got != domain.MaxFailedCodeChecks {
		t.Fatalf("refused guesses extended the wait: %d", got)
	}
	// Another address is untouched.
	other := "bystander@example.invalid"
	request(t, svc, other)
	next++
	if _, err := svc.RecoverKey(t.Context(), other, fmt.Sprintf("%06d", next)); !errors.Is(err, domain.ErrRecoveryNoAccount) {
		t.Fatalf("another address was locked: %v", err)
	}
	clock.advance(time.Duration(start+domain.CodeGuessWindowSeconds+1-clock.NowUnix()) * time.Second)
	if _, err := svc.RecoverKey(t.Context(), address, issue()); !errors.Is(err, domain.ErrRecoveryNoAccount) {
		t.Fatalf("owner still refused after the window: %v", err)
	}
}

// hungUpMail fails every delivery after during ran, as when the client that
// asked for the code hangs up in the middle of it.
type hungUpMail struct{ during func(code string) }

func (m hungUpMail) SendCode(_ context.Context, _, code string) error {
	m.during(code)
	return context.Canceled
}

// A code whose delivery failed gives its place back, never the guesses it
// took. Otherwise somebody who hangs up after five guesses starts again with
// a new code, without a limit and without a mail to the owner.
func TestAFailedDeliveryKeepsTheGuesses(t *testing.T) {
	svc, clock := guessService()
	svc.CodeGen = counterCode()
	const address = "victim@example.invalid"
	tested := 0
	svc.Mail = hungUpMail{func(code string) {
		for range domain.CodeMaxAttempts {
			if _, err := svc.RecoverKey(t.Context(), address, "999999"); !errors.Is(err, domain.ErrCodeUnknown) {
				t.Error(err)
			}
		}
		if _, err := svc.RecoverKey(t.Context(), address, code); errors.Is(err, domain.ErrCodeAttemptsExhausted) {
			tested += domain.CodeMaxAttempts
		}
	}}
	for range 3 * domain.MaxFailedCodeChecks / domain.CodeMaxAttempts {
		if err := svc.RequestCode(t.Context(), address); !errors.Is(err, domain.ErrMailDelivery) {
			t.Fatal(err)
		}
		clock.advance(15 * time.Minute)
	}
	if tested > domain.MaxFailedCodeChecks || failedChecks(svc, address) != domain.MaxFailedCodeChecks {
		t.Fatalf("%d guesses tested against undelivered codes, %d counted, budget %d", tested, failedChecks(svc, address), domain.MaxFailedCodeChecks)
	}
	// The undelivered codes are dead, and one without a guess leaves nothing.
	clock.advance(domain.CodeGuessWindowSeconds * time.Second)
	before := len(svc.Store.(*MemStore).codes)
	var undelivered string
	svc.Mail = hungUpMail{func(code string) { undelivered = code }}
	if err := svc.RequestCode(t.Context(), address); !errors.Is(err, domain.ErrMailDelivery) {
		t.Fatal(err)
	}
	if _, err := svc.RecoverKey(t.Context(), address, undelivered); !errors.Is(err, domain.ErrCodeUnknown) || len(svc.Store.(*MemStore).codes) != before {
		t.Fatalf("undelivered code = %v, %d rows, want %d", err, len(svc.Store.(*MemStore).codes), before)
	}
}

func guessService() (*Service, *fakeClock) {
	svc, clock, _ := testService()
	svc.KeyGen = domain.GenerateAccountKey
	return svc, clock
}

func counterCode() func() (string, error) {
	var mu sync.Mutex
	n := 0
	return func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		return fmt.Sprintf("%06d", n), nil
	}
}

func failedChecks(svc *Service, address string) int {
	m := svc.Store.(*MemStore)
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for _, i := range m.byAddr[domain.AddressHash(address)] {
		total += m.codes[i].Attempts
	}
	return total
}
