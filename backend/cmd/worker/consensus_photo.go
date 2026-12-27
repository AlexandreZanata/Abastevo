package main

import (
	"context"
	"fmt"

	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	evidenceadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
)

// consensusPhoto resolves the photo of one anchor for the consensus. What
// counts is that the photo was validated: its bytes last at most 24 hours and
// the price up to 48. Location is not a trust input.
func consensusPhoto(ctx context.Context, store *evidenceadapters.Store, evidenceID string) (communityapp.PhotoInfo, error) {
	view, err := store.ForCommunity(ctx, evidenceID)
	if err != nil || !view.Validated {
		return communityapp.PhotoInfo{}, err
	}
	dhash, _, err := store.ObjectSignals(ctx, evidenceID)
	if err != nil {
		return communityapp.PhotoInfo{}, err
	}
	return communityapp.PhotoInfo{Found: true, Validated: true, MediaKey: fmt.Sprintf("%016x", dhash)}, nil
}
