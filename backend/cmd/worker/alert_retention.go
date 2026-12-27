package main

import (
	"context"
	"time"

	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
)

// alertPurgeBatches bounds one daily run: the inbox grows with the rules, so a
// single batch would fall behind.
const alertPurgeBatches = 100

// alertInboxPurge removes alert inbox items past their retention (B-BR-PR34).
func alertInboxPurge(purge func(context.Context, time.Time, int) (int64, time.Time, error)) privacyapp.NamedPurge {
	return batchedPurge("alert-inbox", purge)
}

// batchedPurge runs one short transaction per batch until a batch comes back
// short of privacyapp.RetentionBatch.
func batchedPurge(name string, purge func(context.Context, time.Time, int) (int64, time.Time, error)) privacyapp.NamedPurge {
	return privacyapp.NamedPurge{Name: name, Purge: func(ctx context.Context) (privacyapp.CategoryReport, error) {
		report := privacyapp.CategoryReport{}
		now := time.Now()
		for range alertPurgeBatches {
			count, oldest, err := purge(ctx, now, privacyapp.RetentionBatch)
			if err != nil {
				return report, err
			}
			if report.Purged == 0 {
				report.OldestOverdue = oldest
			}
			report.Purged += count
			if count < privacyapp.RetentionBatch {
				break
			}
		}
		return report, nil
	}}
}
