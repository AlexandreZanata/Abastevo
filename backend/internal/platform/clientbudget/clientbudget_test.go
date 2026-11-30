package clientbudget

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// lazyPool never connects: pgxpool opens connections on first use only.
func lazyPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://budget@127.0.0.1:1/budget?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestNewRefusesIncompletePolicies(t *testing.T) {
	pool, key := lazyPool(t), []byte(strings.Repeat("k", 32))
	for name, build := range map[string]func() (*Budget, error){
		"nil pool":   func() (*Budget, error) { return New(nil, key, nil, AccountCreationClass, 5, time.Hour) },
		"short key":  func() (*Budget, error) { return New(pool, key[:31], nil, AccountCreationClass, 5, time.Hour) },
		"bad class":  func() (*Budget, error) { return New(pool, key, nil, "Account Create", 5, time.Hour) },
		"no version": func() (*Budget, error) { return New(pool, key, nil, "account-create", 5, time.Hour) },
		"zero limit": func() (*Budget, error) { return New(pool, key, nil, AccountCreationClass, 0, time.Hour) },
		"no window":  func() (*Budget, error) { return New(pool, key, nil, AccountCreationClass, 5, 0) },
	} {
		if b, err := build(); err == nil || b != nil {
			t.Errorf("%s: budget accepted", name)
		}
	}
	if _, _, err := Account(pool, key[:8], nil); err == nil {
		t.Error("account budgets accepted a short key")
	}
}

func TestSpendRefusesUnresolvableClientBeforeStorage(t *testing.T) {
	creation, _, err := Account(lazyPool(t), []byte(strings.Repeat("k", 32)), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range []string{"not-an-address", "[fe80::1%eth0]:443"} {
		r := httptest.NewRequest("POST", "/v1/accounts/keys", nil)
		r.RemoteAddr = peer
		retry, err := creation.Spend(r)
		if err == nil || retry != 0 {
			t.Errorf("peer %q: retry %v err %v, want an unavailable error", peer, retry, err)
		}
	}
}
