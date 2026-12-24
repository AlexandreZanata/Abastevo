package adapters

import (
	"context"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/alerts"
	alertsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/domain"
)

// PurgeInbox takes at most limit inbox items past their retention out of the
// inbox and reports how many, and the creation time of the oldest one. An item
// of a community price that still stands is kept unlisted (B-BR-PR34).
func (s *Store) PurgeInbox(ctx context.Context, now time.Time, limit int) (int64, time.Time, error) {
	if now.IsZero() || limit < 1 {
		return 0, time.Time{}, errInvalid()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	row, err := q.New(s.Pool).PurgeInbox(ctx, q.PurgeInboxParams{Cutoff: pgTimestamptz(now.Add(-alertsdomain.InboxRetention)), Now: pgTimestamptz(now), RowLimit: int32(limit)})
	if err != nil {
		return 0, time.Time{}, errUnavailable()
	}
	return row.Purged, row.Oldest.Time, nil
}
