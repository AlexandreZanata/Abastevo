package adapters

import (
	"context"
	"errors"
	"fmt"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/cloudsync"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/domain"
)

// EraseSnapshotsBatch removes the restore receipts and up to limit snapshots of
// a deleted account and reports whether nothing is left (B-BR-PR12a). The row is
// the only record of its object, so it goes after the object, and a store
// without object storage keeps both and fails.
func (s *Store) EraseSnapshotsBatch(ctx context.Context, accountID string, limit int) (bool, error) {
	if !domain.ValidID(accountID) || limit < 1 || limit > 1000 {
		return false, domain.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	query, id := q.New(s.Pool), uid(accountID)
	deleted, err := query.IsDeletedAccount(ctx, id)
	if err != nil {
		return false, fmt.Errorf("cloud: erase snapshots: read account: %w", err)
	}
	if !deleted {
		return false, fmt.Errorf("cloud: account is not deleted: %w", domain.ErrNotFound)
	}
	if err = query.PurgeRestores(ctx, id); err != nil {
		return false, fmt.Errorf("cloud: erase restore receipts: %w", err)
	}
	rows, err := query.SnapshotsToErase(ctx, q.SnapshotsToEraseParams{AccountID: id, Limit: int32(limit)})
	if err != nil {
		return false, fmt.Errorf("cloud: list snapshots to erase: %w", err)
	}
	if len(rows) > 0 && s.Objects == nil {
		return false, errors.New("cloud: snapshots kept: no object storage to erase them from")
	}
	for _, row := range rows {
		if err = s.Objects.Delete(ctx, row.ObjectKey); err != nil {
			return false, fmt.Errorf("cloud: erase snapshot object: %w", err)
		}
		if err = query.EraseSnapshot(ctx, q.EraseSnapshotParams{AccountID: id, SnapshotID: row.SnapshotID}); err != nil {
			return false, fmt.Errorf("cloud: erase snapshot: %w", err)
		}
	}
	left, err := query.HasSnapshots(ctx, id)
	if err != nil {
		return false, fmt.Errorf("cloud: check the snapshots left: %w", err)
	}
	return !left, nil
}
