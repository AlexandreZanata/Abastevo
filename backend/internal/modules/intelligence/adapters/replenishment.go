package adapters

import (
	"context"
	"errors"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

// A dispatcher with permission to record a movement cannot obtain a
// management snapshot unless the same membership may also manage tanks.
func (s *Store) Replenishment(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, tankID string) (app.ReplenishmentView, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.MovementPolicy(false), false, func(tx pgx.Tx) (app.ReplenishmentView, error) {
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.TankPolicy(false), false); err != nil {
			return app.ReplenishmentView{}, err
		}
		basis, err := intelligence.New(tx).ReplenishmentBasis(ctx, intelligence.ReplenishmentBasisParams{OrgID: org, TankID: tankID})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ReplenishmentView{}, app.ErrNotFound
		}
		if err != nil {
			return app.ReplenishmentView{}, err
		}
		return app.ReplenishmentView{
			TankID: basis.TankID, Product: basis.Product, Unit: basis.Unit, CapacityMilli: basis.CapacityMilli,
			BalanceMilli: basis.BalanceMilli, AsOf: basis.AsOf.Time.UTC().Format(time.RFC3339Nano),
			Days: basis.Days, Dispenses: basis.Dispenses, DispensedMilli: basis.DispensedMilli,
		}, nil
	})
}
