package main

import (
	"context"
	"errors"
	"fmt"

	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	stationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
)

// stationDocumentBatch bounds one pass; the pass repeats every minute.
const stationDocumentBatch = 200

// withStationDocuments adds the documents of station requests to the private
// storage sweep, so no copy outlives its 24 hours by more than one pass
// (B-BR-BO-38). A document that could not be deleted fails the pass, exactly
// like a price photo. The same pass erases the expired challenges that no
// document used.
func withStationDocuments(sweep func(context.Context) (evidenceapp.SweepReport, error), documents stationapp.ProofPorts) func(context.Context) (evidenceapp.SweepReport, error) {
	return func(ctx context.Context) (evidenceapp.SweepReport, error) {
		report, err := sweep(ctx)
		// A challenge needs no storage, so it ends in any case (BR-CLAIM-036).
		if documents.Proofs != nil {
			if _, eraseErr := documents.Proofs.EraseUnusedChallenges(ctx, stationDocumentBatch); eraseErr != nil {
				err = errors.Join(err, fmt.Errorf("station challenges: %w", eraseErr))
			}
		}
		// Without storage no document was ever accepted.
		if documents.Bytes == nil {
			return report, err
		}
		if _, purgeErr := stationapp.PurgeExpired(ctx, documents, stationDocumentBatch); purgeErr != nil {
			return report, errors.Join(err, fmt.Errorf("station documents: %w", purgeErr))
		}
		return report, err
	}
}
