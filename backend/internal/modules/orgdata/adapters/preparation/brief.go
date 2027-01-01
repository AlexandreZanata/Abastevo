package preparation

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RegionalBrief prepares an internal preview only. It does not create a
// public route, issue access to a buyer or persist the source files.
func RegionalBrief(ctx context.Context, pool *pgxpool.Pool, key string, revision int64, directory string) (domain.Brief, error) {
	if pool == nil || directory == "" {
		return domain.Brief{}, app.ErrUnavailable
	}
	read := func() (adapters.AdmittedDataset, error) {
		var entry adapters.AdmittedDataset
		err := database.WithOrgBootstrapTx(ctx, pool, func(tx pgx.Tx) error {
			catalog, err := adapters.OpenCatalog(ctx, tx)
			if err != nil {
				return err
			}
			entry, err = catalog.ReadAdmitted(ctx, key, revision)
			return err
		})
		return entry, err
	}
	entry, err := read()
	if err != nil {
		return domain.Brief{}, err
	}
	d := entry.Definition
	manifest, snapshot, err := enterpriseexport.ReadVerifiedCore(ctx, directory, d.Snapshot, d.MatchManifest)
	if err != nil {
		return domain.Brief{}, err
	}
	brief, err := domain.BuildBrief(d, entry.Reviews[:], manifest, snapshot)
	if err != nil {
		return domain.Brief{}, err
	}
	current, err := read()
	if err != nil {
		return domain.Brief{}, err
	}
	if current != entry {
		return domain.Brief{}, domain.ErrRightsPending
	}
	return brief, nil
}
