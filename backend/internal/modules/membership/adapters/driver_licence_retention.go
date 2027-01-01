package adapters

import (
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/membership"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PurgeDriverLicences deletes the licence data of who lost the access 90 days
// ago, in every company (BR-IDN-040). The database refuses any other deletion.
// The choice is made again under the lock of the company, so a hold, a new
// access or a merge that is being saved meanwhile keeps the data. One company's
// failure never holds back the others.
func PurgeDriverLicences(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	rows, err := pool.Query(ctx, `SELECT org_id::text FROM org_platform_index ORDER BY org_id`)
	if err != nil {
		return 0, err
	}
	companies, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	var total int64
	var failed error
	for _, raw := range companies {
		org, err := kernel.ParseOrgID(raw)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		scope, err := kernel.NewOrgScope(org)
		if err == nil {
			err = database.WithOrgTx(ctx, pool, scope, func(tx pgx.Tx) error {
				queries := q.New(tx)
				if due, err := queries.LockExpiredDriverProfiles(ctx, raw); err != nil || due == 0 {
					return err
				}
				purged, err := queries.DeleteExpiredDriverProfiles(ctx, q.DeleteExpiredDriverProfilesParams{OrgID: raw})
				total += purged
				return err
			})
		}
		failed = errors.Join(failed, err)
	}
	return total, failed
}
