package adapters

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	dbprivacy "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/privacy"
	legal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/legalterms"
)

// CanEvaluateOCR checks one verified capture against the current consent and
// existing expiry windows. A private evaluator must check at the point of use
// because a previous result can expire or be withdrawn. The check exposes no
// photo bytes, storage reference or owner identifiers.
func (s *ConsentStore) CanEvaluateOCR(ctx context.Context, captureID string) (bool, error) {
	var id pgtype.UUID
	if err := id.Scan(captureID); err != nil || !id.Valid {
		return false, nil
	}
	return dbprivacy.New(s.pool).CanEvaluateOCR(ctx, dbprivacy.CanEvaluateOCRParams{
		CaptureID: id, TermsVersion: legal.Version, TermsDigest: legal.Digest,
	})
}
