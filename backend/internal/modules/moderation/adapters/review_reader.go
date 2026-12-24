package adapters

import (
	"context"

	dbmoderation "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/moderation"
)

// CaseInReview reports whether an operator is reviewing any of these
// observations or evidence objects. Report-only (OPEN) and closed cases
// do not count.
func (s *Store) CaseInReview(ctx context.Context, observationIDs, evidenceIDs []string) (bool, error) {
	found, err := dbmoderation.New(s.pool).HasCaseInReview(ctx, dbmoderation.HasCaseInReviewParams{
		ObservationIds: observationIDs, EvidenceIds: evidenceIDs,
	})
	return found.Bool, err
}
