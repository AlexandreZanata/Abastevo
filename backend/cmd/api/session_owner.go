package main

import (
	"context"
	"errors"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	feedbackdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type validateAccess = func(ctx context.Context, familyID, accessToken string) (string, error)

// feedbackSession names the session verdicts of the feedback handler: a dead
// account is a forbidden author, any other refusal is an invalid session, and
// an outage stays an outage.
func feedbackSession(validate validateAccess) validateAccess {
	owner := sessionOwner(validate)
	return func(ctx context.Context, familyID, accessToken string) (string, error) {
		id, err := owner(ctx, familyID, accessToken)
		if err == nil || errors.Is(err, httpapi.ErrProofUnavailable) {
			return id, err
		}
		switch accountdomain.VerdictCode(err) {
		case "account-suspended", "account-deleted":
			return "", feedbackdomain.ErrAuthorForbidden
		default:
			return "", feedbackdomain.ErrSessionInvalid
		}
	}
}

// sessionOwner keeps an outage apart from a refused proof for the products
// that only see the account identifier. Without it a database failure signs
// their customers out with "invalid key".
func sessionOwner(validate validateAccess) validateAccess {
	return func(ctx context.Context, familyID, accessToken string) (string, error) {
		owner, err := validate(ctx, familyID, accessToken)
		if err == nil {
			return owner, nil
		}
		switch accountdomain.VerdictCode(err) {
		case "invalid-value", "oidc-unavailable", "key-unavailable":
			return "", httpapi.ErrProofUnavailable
		default:
			return "", err
		}
	}
}
