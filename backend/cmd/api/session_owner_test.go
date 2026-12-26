package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	feedbackdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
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

func TestFeedbackSessionKeepsOutagesApartFromRefusals(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err, want error
	}{
		{"open", nil, nil},
		{"outage", errors.New("connection refused"), httpapi.ErrProofUnavailable},
		{"timeout", context.DeadlineExceeded, httpapi.ErrProofUnavailable},
		{"suspended", accountdomain.ErrAccountSuspended, feedbackdomain.ErrAuthorForbidden},
		{"expired", accountdomain.ErrSessionExpired, feedbackdomain.ErrSessionInvalid},
		{"unknown", accountdomain.ErrSessionInvalid, feedbackdomain.ErrSessionInvalid},
	} {
		id, err := feedbackSession(func(context.Context, string, string) (string, error) { return "account", tc.err })(context.Background(), "family", "access")
		if !errors.Is(err, tc.want) || (err == nil) != (id == "account") {
			t.Errorf("%s: got %q, %v, want %v", tc.name, id, err, tc.want)
		}
	}
}
