package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// LinkProviderWithProof binds a verified subject to the account of a recent
// sign-in, checking the account and session again under the lock.
func (m *MemStore) LinkProviderWithProof(_ context.Context, proof domain.SessionProof, link domain.ProviderLink) (domain.ProviderLink, error) {
	if link.Issuer == "" || link.Issuer != domain.ProviderIssuer(link.Provider) || link.Subject == "" || link.AccountID != proof.AccountID {
		return domain.ProviderLink{}, domain.ErrOIDCWrongAudience
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.verifyProfileAccessLocked(proof, true); err != nil {
		return domain.ProviderLink{}, err
	}
	if existing := m.links[proof.AccountID][link.Provider]; existing.Subject == link.Subject && existing.Issuer == link.Issuer {
		return existing, nil
	}
	if err := m.linkProviderLocked(link); err != nil {
		return domain.ProviderLink{}, err
	}
	return link, nil
}
