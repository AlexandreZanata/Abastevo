package main

import (
	"errors"
	"fmt"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	identityauth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// proofError keeps a refusal of the proof and marks every other failure of the
// check, so that the handler answers 503 and the phone keeps its registration.
func proofError(err error) error {
	if err == nil || identityauth.Refused(err) {
		return err
	}
	return fmt.Errorf("%w: %w", httpapi.ErrProofUnchecked, err)
}

// signedOwnerError is proofError in the terms of the signed account routes.
func signedOwnerError(err error) error {
	if identityauth.Refused(err) {
		return subscriptiondomain.ErrUnauthorized
	}
	return subscriptiondomain.ErrUnavailable
}

// deviceKeyError lets the binding tell an unknown key from a failed lookup.
func deviceKeyError(err error) error {
	if errors.Is(err, identityadapters.ErrKeySourceUnavailable) {
		return accountdomain.ErrKeyUnavailable
	}
	return err
}
