package main

import (
	"context"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type validateAccess = func(ctx context.Context, familyID, accessToken string) (string, error)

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
