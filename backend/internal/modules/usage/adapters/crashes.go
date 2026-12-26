package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/usage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
)

var errCrash = errors.New("invalid crash record")

func (s Store) RecordCrash(ctx context.Context, c domain.Crash) error {
	if !c.Valid() {
		return errCrash
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	return usage.New(s.Pool).CountAndroidCrash(ctx, usage.CountAndroidCrashParams{Signature: hex.EncodeToString(digest[:]), Report: raw})
}

func (s Store) CrashGroups(ctx context.Context) ([]domain.CrashGroup, error) {
	rows, err := usage.New(s.Pool).TopAndroidCrashes(ctx)
	if err != nil {
		return nil, err
	}
	groups := make([]domain.CrashGroup, 0, len(rows))
	for _, r := range rows {
		var c domain.Crash
		if json.Unmarshal(r.Report, &c) != nil || !c.Valid() {
			return nil, errCrash
		}
		groups = append(groups, domain.CrashGroup{Signature: r.Signature, Count: r.Total, Report: c})
	}
	return groups, nil
}

// PurgeCrashes drains the expired days in separate bounded transactions.
// New reports are counted in the current UTC day, outside this sweep.
func (s Store) PurgeCrashes(ctx context.Context, limit int32) (int64, time.Time, error) {
	if limit <= 0 {
		return 0, time.Time{}, errCrash
	}
	q := usage.New(s.Pool)
	oldest, err := q.OldestOverdueCrash(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, time.Time{}, nil
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, oldest.Time, err
		}
		count, err := q.PurgeAndroidCrashes(ctx, limit)
		total += count
		if err != nil || count < int64(limit) {
			return total, oldest.Time, err
		}
	}
}
