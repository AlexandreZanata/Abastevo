package application

import (
	"context"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"time"
)

const FleetDriverReserve FleetAction = 6
const FleetDriverRead FleetAction = 7

func DriverReservePolicy(write bool) access.Policy {
	p := access.Policy{Permission: "trip.trip.start", Capability: "organizations", Effect: access.Read}
	if write {
		p.Effect = access.OperationalWrite
	}
	return p
}

type DriverReservation struct {
	ID    string    `json:"reservation_id"`
	Start time.Time `json:"starts_at"`
	End   time.Time `json:"ends_at"`
	State string    `json:"state"`
}
type FreeWindow struct {
	Start time.Time `json:"starts_at"`
	End   time.Time `json:"ends_at"`
}
type DriverSchedule struct {
	AssetID     string              `json:"asset_id"`
	EvaluatedAt time.Time           `json:"evaluated_at"`
	Free        []FreeWindow        `json:"free"`
	Items       []DriverReservation `json:"items"`
}
type DriverReservations interface {
	DriverSchedule(context.Context, kernel.OrgScope, FleetActor, string, string, fleet.ReservationWindow) (DriverSchedule, error)
	DriverReserve(context.Context, kernel.OrgScope, FleetActor, string, string, ReservationRequest) (ReservationResult, bool, error)
	DriverCancel(context.Context, kernel.OrgScope, FleetActor, string, ReservationAct) (ReservationResult, bool, error)
}

func (s ReservationService) DriverAction(ctx context.Context, scope kernel.OrgScope, actor FleetActor, decision access.Decision, write bool, run func(DriverReservations, string) error) error {
	member := decision.Subject().MembershipID()
	return s.guarded(ctx, scope, actor, decision, member, DriverReservePolicy(write), func() error {
		db, ok := s.Repository.(DriverReservations)
		if !ok {
			return ErrUnavailable
		}
		return run(db, member)
	})
}
func DriverReservationDigest(scope kernel.OrgScope, member, requestHash string) string {
	return digest(1, "fleet.driver.reservation", scope.OrgID().String(), member, requestHash)
}
