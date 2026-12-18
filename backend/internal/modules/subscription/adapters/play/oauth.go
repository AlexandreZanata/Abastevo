package play

import (
	"context"
	"net/http"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/googleauth"
)

const (
	googleTokenURI = googleauth.TokenURI
	publisherScope = "https://www.googleapis.com/auth/androidpublisher"
)

// ServiceAccount mints Google OAuth access tokens for the Android Publisher
// API through the shared googleauth service account, mapping its failures to
// the subscription domain errors.
type ServiceAccount struct {
	*googleauth.ServiceAccount
}

// NewServiceAccount parses a service account JSON key.
func NewServiceAccount(keyJSON []byte, client *http.Client) (*ServiceAccount, error) {
	account, err := googleauth.New(keyJSON, publisherScope, client, domain.ProviderTimeout)
	if err != nil {
		return nil, domain.ErrInvalid
	}
	return &ServiceAccount{ServiceAccount: account}, nil
}

// AccessToken returns a cached bearer token, refreshing it a minute early.
func (s *ServiceAccount) AccessToken(ctx context.Context) (string, error) {
	token, err := s.ServiceAccount.AccessToken(ctx)
	if err != nil || !domain.ValidToken(token) {
		return "", domain.ErrUnavailable
	}
	return token, nil
}
