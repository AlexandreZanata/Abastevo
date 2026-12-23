package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// Presence decides the band that a photo receipt keeps (B-BR-COIN-03). It is
// empty, so nothing is stored, while the program is off and for a contributor
// whose account has not joined. A failure returns the band that is safe to
// store with the error: empty before the account is known to have joined,
// UNKNOWN after. It never returns NEAR with an error, and the error never
// holds the position.
func (s *Service) Presence(ctx context.Context, contributorID, stationID string, at Position) (domain.Presence, error) {
	if !s.On() {
		return "", nil
	}
	if !domain.ValidID(contributorID) || !domain.ValidID(stationID) {
		return "", domain.ErrInvalid
	}
	joined, err := s.Store.Joined(ctx, contributorID)
	if err != nil {
		return "", domain.ErrUnavailable
	}
	if !joined {
		return "", nil
	}
	if !at.Usable() {
		return domain.Unknown, nil
	}
	if s.Distance == nil {
		return domain.Unknown, domain.ErrUnavailable
	}
	meters, pinned, err := s.Distance(ctx, stationID, at.Latitude, at.Longitude)
	if err != nil {
		return domain.Unknown, domain.ErrUnavailable
	}
	return domain.Band(at.Fix, pinned, meters), nil
}
