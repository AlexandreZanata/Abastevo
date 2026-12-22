//go:build integration

package adapters

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

func admittedBefore(t *testing.T, store *PGStore, now int64, count int) {
	t.Helper()
	if _, err := store.pool.Exec(t.Context(), `TRUNCATE account_key_admission_events`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(t.Context(), "INSERT INTO account_key_admission_events (admitted_at) SELECT $1 FROM generate_series(1, $2)", now, count); err != nil {
		t.Fatal(err)
	}
}

// A campaign brings real people: the hundredth account of an hour is not the
// last one of the country (B-BR-A01). The ceiling is the deployment's, and its
// first refusal reaches the operator.
func TestTheCountryCreatesMoreThanAHundredAccountsAnHour(t *testing.T) {
	svc, clock, _ := freshService(t)
	store := svc.Store.(*PGStore)
	var refused []string
	store.OnBudgetRefused = func(_ context.Context, budget string) { refused = append(refused, budget) }

	admittedBefore(t, store, clock.NowUnix(), 100)
	if _, err := svc.CreateKeyAccount(t.Context(), "person101"); err != nil {
		t.Fatalf("person 101 of the hour: %v", err)
	}
	admittedBefore(t, store, clock.NowUnix(), domain.MaxKeyAccountsPerHour-1)
	if _, err := svc.CreateKeyAccount(t.Context(), "lastperson"); err != nil {
		t.Fatalf("last place of the default budget: %v", err)
	}
	if len(refused) != 0 {
		t.Fatalf("operator heard %v before any refusal", refused)
	}
	if _, err := svc.CreateKeyAccount(t.Context(), "onebeyond"); !errors.Is(err, domain.ErrAggregateExhausted) {
		t.Fatalf("beyond the default budget: %v", err)
	}
	store.MaxAccountsPerHour = domain.MaxKeyAccountsPerHour + 1
	if _, err := svc.CreateKeyAccount(t.Context(), "raisedbudget"); err != nil {
		t.Fatalf("raised budget: %v", err)
	}
	pgRequest(t, svc, "ana@example.invalid")
	if _, err := svc.SignUp(t.Context(), "Ana Silva", "ana@example.invalid", "482916"); !errors.Is(err, domain.ErrAggregateExhausted) {
		t.Fatalf("email sign-up beyond the budget: %v", err)
	}
	if want := []string{BudgetAccounts, BudgetAccounts}; !slices.Equal(refused, want) {
		t.Fatalf("operator heard %v, want %v", refused, want)
	}
}

// The person who asks for a code always reads the same 202, so the operator is
// the only one who can learn that no mail goes out any more.
func TestAnExhaustedMailBudgetReachesTheOperator(t *testing.T) {
	svc, _, mail := freshService(t)
	store := NewPGStoreWithCodeLimit(svc.Store.(*PGStore).pool, domain.MinAggregateCodesPerHour)
	var refused []string
	store.OnBudgetRefused = func(_ context.Context, budget string) { refused = append(refused, budget) }
	svc.Store = store
	if _, err := store.pool.Exec(t.Context(), `INSERT INTO account_email_codes(id,address_hash,salt,hash,issued_at)
		SELECT gen_random_uuid(), 'other-'||n, 'salt', 'hash', to_timestamp($1::bigint) FROM generate_series(1,$2) n`, svc.Clock.NowUnix(), domain.MinAggregateCodesPerHour); err != nil {
		t.Fatal(err)
	}
	if err := svc.RequestCode(t.Context(), "ana@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if mail.count() != 0 || !slices.Equal(refused, []string{BudgetEmailCodes}) {
		t.Fatalf("mails %d, operator heard %v", mail.count(), refused)
	}
}
