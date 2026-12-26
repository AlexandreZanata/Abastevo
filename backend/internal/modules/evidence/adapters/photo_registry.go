package adapters

import (
	"context"
	"errors"
	"time"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
)

// PurgePhotoRegistry removes at most limit records of photos past their twelve
// months (B-BR-C03) in one transaction, and reports how many and the first
// submission of the oldest. From then on the same bytes are a new photo.
func (s *Store) PurgePhotoRegistry(ctx context.Context, now time.Time, limit int) (int64, time.Time, error) {
	batch, err := checkBatch(limit)
	if err != nil {
		return 0, time.Time{}, err
	}
	if now.IsZero() {
		return 0, time.Time{}, errors.New("evidence: registry purge needs a clock")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	row, err := evidence.New(s.pool).PurgePhotoRegistry(ctx, evidence.PurgePhotoRegistryParams{
		Cutoff: pgTime(application.PhotoRegistryCutoff(now)), Batch: batch})
	return row.Purged, row.Oldest.Time, err
}
