package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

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

func (s Store) PurgeCrashes(ctx context.Context, limit int32) (int64, error) {
	return usage.New(s.Pool).PurgeAndroidCrashes(ctx, limit)
}
