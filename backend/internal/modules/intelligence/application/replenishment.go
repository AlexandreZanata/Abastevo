package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// ReplenishmentView contains observed amounts only. Lead time, assumptions
// and the calculated order date remain on the authenticated company screen.
type ReplenishmentView struct {
	TankID         string `json:"tank_id"`
	Product        string `json:"product"`
	Unit           string `json:"unit"`
	CapacityMilli  int64  `json:"capacity_milli"`
	BalanceMilli   int64  `json:"balance_milli"`
	AsOf           string `json:"as_of"`
	Days           int32  `json:"days"`
	Dispenses      int64  `json:"dispenses"`
	DispensedMilli int64  `json:"dispensed_milli"`
}

func (s Service) Replenishment(ctx context.Context, scope kernel.OrgScope, actor Actor, member, tankID string) (ReplenishmentView, error) {
	if !s.ready() {
		return ReplenishmentView{}, ErrUnavailable
	}
	if !canonicalID(tankID) {
		return ReplenishmentView{}, ErrInvalid
	}
	return s.Repository.Replenishment(ctx, scope, actor, member, tankID)
}
