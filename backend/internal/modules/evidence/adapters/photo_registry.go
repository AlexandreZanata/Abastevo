package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
)

// PurgePhotoRegistry removes at most limit records of photos past their twelve
// months (B-BR-C03) in one transaction, and reports how many and the first
// submission of the oldest. From then on the same bytes are a new photo. The
// finished uploads of those bytes lose their SHA-256 with the record.
func (s *Store) PurgePhotoRegistry(ctx context.Context, now time.Time, limit int) (int64, time.Time, error) {
	cutoff, batch, err := registryBounds(now, limit)
	if err != nil {
		return 0, time.Time{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	row, err := evidence.New(s.pool).PurgePhotoRegistry(ctx, evidence.PurgePhotoRegistryParams{Cutoff: cutoff, Batch: batch})
	return row.Purged, row.Oldest.Time, err
}

// ClearPhotoClaims takes the SHA-256 of the photo out of at most limit upload
// records past the same twelve months, oldest first, and reports like
// PurgePhotoRegistry. The upload must be over. The record stays, and a replay of
// its request is refused as a different one.
func (s *Store) ClearPhotoClaims(ctx context.Context, now time.Time, limit int) (int64, time.Time, error) {
	cutoff, batch, err := registryBounds(now, limit)
	if err != nil {
		return 0, time.Time{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	row, err := evidence.New(s.pool).ClearPhotoClaims(ctx, evidence.ClearPhotoClaimsParams{Cutoff: cutoff, Batch: batch})
	return row.Purged, row.Oldest.Time, err
}

func registryBounds(now time.Time, limit int) (pgtype.Timestamptz, int32, error) {
	batch, err := checkBatch(limit)
	if err == nil && now.IsZero() {
		err = errors.New("evidence: the photo registry needs a clock")
	}
	return pgTime(application.PhotoRegistryCutoff(now)), batch, err
}
