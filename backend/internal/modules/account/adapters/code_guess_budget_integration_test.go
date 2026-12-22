//go:build integration

package adapters

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// Parallel guesses across several live codes stop at the per-code bound, and
// the whole address stops at the window budget. The owner with the right code
// is served below the bound and again when the window ends (B-BR-A02).
func TestPGParallelGuessesStopAtTheAddressBudget(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := t.Context()
	var issued atomic.Int64
	svc.CodeGen = func() (string, error) { return fmt.Sprintf("%06d", issued.Add(1)), nil }
	latest := func() string { return fmt.Sprintf("%06d", issued.Load()) }
	const address = "guessed-owner@example.invalid"
	pgRequest(t, svc, address)
	owner, err := svc.SignUp(ctx, "Ana Silva", address, latest())
	if err != nil {
		t.Fatal(err)
	}
	pool := svc.Store.(*PGStore).pool
	checks := func() (total, most int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(attempts), 0)::int, COALESCE(max(attempts), 0)::int
			FROM account_email_codes WHERE address_hash = $1`, domain.AddressHash(address)).Scan(&total, &most); err != nil {
			t.Fatal(err)
		}
		return total, most
	}
	guess := func(times int) {
		t.Helper()
		var wg sync.WaitGroup
		for range times {
			wg.Go(func() {
				if _, err := svc.RecoverKey(ctx, address, "999999"); !errors.Is(err, domain.ErrCodeUnknown) {
					t.Errorf("wrong guess: %v", err)
				}
			})
		}
		wg.Wait()
	}

	// Four live codes: each one sees five guesses, not five per newest code.
	first := issued.Load() + 1
	for range domain.MaxCodesPerAddressPerHour - 1 {
		clock.advance(domain.ResendCooldownSeconds * time.Second)
		pgRequest(t, svc, address)
	}
	guess(domain.CodeMaxAttempts - 1)
	if total, most := checks(); total != 4*(domain.CodeMaxAttempts-1) || most != domain.CodeMaxAttempts-1 {
		t.Fatalf("four wrong guesses: total %d, most on one code %d", total, most)
	}
	guess(20)
	if total, most := checks(); total != 4*domain.CodeMaxAttempts || most != domain.CodeMaxAttempts {
		t.Fatalf("parallel guesses: total %d, most on one code %d", total, most)
	}
	for n := first; n <= issued.Load(); n++ {
		if _, err := svc.RecoverKey(ctx, address, fmt.Sprintf("%06d", n)); !errors.Is(err, domain.ErrCodeAttemptsExhausted) {
			t.Fatalf("code %d still open: %v", n, err)
		}
	}

	// The owner is not locked out by that: a new code works, typing mistakes
	// included, and the old session ends as in every recovery.
	clock.advance(time.Hour)
	pgRequest(t, svc, address)
	guess(2)
	if _, err := svc.RecoverKey(ctx, address, latest()); err != nil {
		t.Fatalf("owner refused below the budget: %v", err)
	}
	if _, err := svc.ValidateAccess(ctx, owner.Session.FamilyID, owner.Session.AccessToken); err == nil {
		t.Fatal("recovery kept the old session")
	}

	// The stranger spends the rest. Then right and wrong codes read alike and
	// add nothing, until the window has passed.
	for range 3 {
		clock.advance(domain.CodeTTLSeconds * time.Second)
		pgRequest(t, svc, address)
		guess(20)
	}
	spent, _ := checks()
	if spent != domain.MaxFailedCodeChecks {
		t.Fatalf("budget stopped at %d failed checks", spent)
	}
	clock.advance(time.Hour)
	pgRequest(t, svc, address)
	if _, err := svc.RecoverKey(ctx, address, latest()); !errors.Is(err, domain.ErrCodeUnknown) {
		t.Fatalf("right code while the budget is spent: %v", err)
	}
	guess(20)
	if total, _ := checks(); total != spent {
		t.Fatalf("refused guesses extended the wait: %d -> %d", spent, total)
	}
	clock.advance(domain.CodeGuessWindowSeconds * time.Second)
	pgRequest(t, svc, address)
	if _, err := svc.RecoverKey(ctx, address, latest()); err != nil {
		t.Fatalf("owner refused after the window: %v", err)
	}
}
