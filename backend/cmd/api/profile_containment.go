package main

import (
	"context"
	"errors"
	"net/http"

	profiledomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// privateProfileUnavailable contains representation routes that are not open.
// Module handlers stay testable, but a bearer token alone never exposes private
// reads or enables business writes. Requests and their documents open with
// ANPFUEL_STATION_CLAIMS_ENABLED, behind requireSignedProfile; editing,
// replies, prices and agreements have no switch.
func privateProfileUnavailable(_ http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "profile.integration-pending", "private representation temporarily unavailable", nil)
	})
}

type signedProfileOwner struct{}

// maxProfileBody is the largest signed request: one document in base64.
const maxProfileBody = (profiledomain.MaxProofBytes+2)/3*4 + (8 << 10)

// requireSignedProfile asks for the device's signature on every request and
// keeps the account it belongs to, for signedProfileSession to compare.
func requireSignedProfile(owner func(*http.Request) (string, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			account, err := owner(r)
			if err != nil || account == "" {
				httpapi.WriteError(w, r, http.StatusUnauthorized, "claim.session-invalid", "valid account session required", nil)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), signedProfileOwner{}, account)))
		})
	}
}

// signedProfileSession accepts a session only for the account that signed.
func signedProfileSession(validate func(context.Context, string, string) (string, error)) func(context.Context, string, string) (string, error) {
	return func(ctx context.Context, family, access string) (string, error) {
		account, err := validate(ctx, family, access)
		if err != nil {
			return "", err
		}
		if signed, _ := ctx.Value(signedProfileOwner{}).(string); signed == "" || signed != account {
			return "", errors.New("signature and session belong to different accounts")
		}
		return account, nil
	}
}
