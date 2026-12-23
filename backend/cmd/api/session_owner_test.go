package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestSessionOwnerKeepsOutagesApartFromRefusals(t *testing.T) {
	answer := func(owner string, err error) error {
		got, out := sessionOwner(func(context.Context, string, string) (string, error) { return owner, err })(context.Background(), "family", "access")
		if err != nil && got != "" {
			t.Fatalf("owner %q returned with an error", got)
		}
		return out
	}
	if err := answer("account", nil); err != nil {
		t.Fatal(err)
	}
	for _, outage := range []error{errors.New("connection refused"), context.DeadlineExceeded, accountdomain.ErrKeyUnavailable} {
		if err := answer("", outage); !errors.Is(err, httpapi.ErrProofUnavailable) {
			t.Errorf("%v = %v, want an outage", outage, err)
		}
	}
	for _, refusal := range []error{
		accountdomain.ErrCodeUnknown, accountdomain.ErrSessionExpired, accountdomain.ErrSessionRevoked,
		accountdomain.ErrAccountSuspended, fmt.Errorf("wrapped: %w", accountdomain.ErrSessionInvalid),
	} {
		if err := answer("", refusal); err == nil || errors.Is(err, httpapi.ErrProofUnavailable) {
			t.Errorf("%v = %v, want a refusal", refusal, err)
		}
	}
}
