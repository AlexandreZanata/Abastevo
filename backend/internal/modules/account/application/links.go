package application

import (
	"context"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// LinkProvider binds a verified external subject to the FREE account of a
// recent sign-in (P13-T03B, B-BR-A03). The OIDC token is the only proof of
// the subject: equal email strings never merge accounts (no code path
// consults Email as a key). Cross-account binds refuse with
// ErrLinkCrossAccount; same-account relinks converge idempotently.
func (s *Service) LinkProvider(ctx context.Context, familyID, accessToken, provider, rawToken, audience, nonce string) (domain.ProviderLink, error) {
	if !domain.ValidProvider(provider) {
		return domain.ProviderLink{}, domain.ErrOIDCUnknownIssuer
	}
	// The session check comes before the verification, so a refused session
	// neither burns the single-use nonce nor fetches JWKS.
	proof, err := s.validateSessionProof(ctx, familyID, accessToken, true)
	if err != nil {
		return domain.ProviderLink{}, err
	}
	if s.Verifier == nil {
		return domain.ProviderLink{}, domain.ErrOIDCUnavailable
	}
	subject, err := s.Verifier.Verify(ctx, provider, rawToken, audience, nonce)
	if err != nil {
		return domain.ProviderLink{}, err
	}
	// Verification can take time. The store checks the session again
	// under the account and family locks at the time of the write.
	proof.Now = s.Clock.NowUnix()
	return s.Store.LinkProviderWithProof(ctx, proof, domain.ProviderLink{
		AccountID: proof.AccountID, Provider: provider, Issuer: subject.Issuer,
		Subject: subject.Subject, Email: subject.Email, LinkedAt: proof.Now,
	})
}

// UnlinkProvider removes one provider binding. The store refuses the last
// login method (ErrLastLoginMethod) and unknown bindings
// (ErrProviderNotLinked) atomically with the delete.
func (s *Service) UnlinkProvider(ctx context.Context, accountID, provider string) error {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return domain.ErrAccountNotFound
	}
	if !domain.ValidProvider(provider) {
		return domain.ErrOIDCUnknownIssuer
	}
	return s.Store.UnlinkProvider(ctx, accountID, provider)
}

// ListProviders returns the provider bindings of one account.
func (s *Service) ListProviders(ctx context.Context, accountID string) ([]domain.ProviderLink, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return nil, domain.ErrAccountNotFound
	}
	return s.Store.ListProviders(ctx, accountID)
}
