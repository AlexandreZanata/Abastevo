package adapters

import (
	"context"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/maintenance"
	fleetapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// OpenWork answers whether a work order that did not end points to the asset
// (BR-FLEET-010, B-BR-EMP-205).
type OpenWork struct{}

var _ fleetapp.AssetOpenWork = OpenWork{}

func (OpenWork) OpenAssetWorkTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, asset string) ([]fleetapp.OpenWorkKind, error) {
	if tx == nil || scope.Validate() != nil || !validMaintenanceID(asset) || database.ValidateOrgDBTX(ctx, tx, scope) != nil {
		return nil, fleetapp.ErrUnavailable
	}
	open, err := q.New(tx).OpenWorkOrderOnAsset(ctx, q.OpenWorkOrderOnAssetParams{OrgID: scope.OrgID().String(), AssetID: asset})
	if err != nil {
		return nil, fleetapp.ErrUnavailable
	}
	if open {
		return []fleetapp.OpenWorkKind{fleetapp.OpenWorkOrder}, nil
	}
	return nil, nil
}
