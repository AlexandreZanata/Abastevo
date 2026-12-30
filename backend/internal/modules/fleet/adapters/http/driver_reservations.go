package http

import (
	"context"
	"errors"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const ownReservations = AssetPrefix + "/{asset_id}/reservations/mine/"

type driverWindow struct {
	companyRequest
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}
type driverBooking struct {
	orgapi.Command
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	Purpose  string `json:"purpose"`
}
type driverCancellation struct {
	orgapi.Command
	ReservationID string `json:"reservation_id"`
}

func registerDriverReservations(owned chi.Router, service app.ReservationService, gateway orgapi.Gateway, authorization access.Authorization) error {
	resource := ownAssignmentsResource{}
	read := orgapi.Rule{Permission: "trip.trip.start", CompanyOnly: true, Success: 200}
	write := read
	write.Write = true
	if err := guarded.Register(owned, ownReservations+"list", gateway, read, authorization, app.DriverReservePolicy(false), resource, func(ctx context.Context, p orgapi.Principal, dn access.Decision, in driverWindow) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		asset, err := assetPathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		start, err := wireInstant(&in.StartsAt)
		if err != nil {
			return nil, orgapi.Malformed
		}
		end, err := wireInstant(&in.EndsAt)
		if err != nil {
			return nil, orgapi.Malformed
		}
		window, err := d.NewReservationWindow(*start, *end)
		if err != nil {
			return nil, orgapi.Malformed
		}
		var result app.DriverSchedule
		err = service.DriverAction(ctx, p.Scope, actor, dn, false, func(db app.DriverReservations, member string) error {
			var err error
			result, err = db.DriverSchedule(ctx, p.Scope, actor, member, asset, window)
			return err
		})
		if err != nil {
			return nil, reservationMapped(err)
		}
		return result, nil
	}); err != nil {
		return err
	}
	if err := guarded.Register(owned, ownReservations+"request", gateway, write, authorization, app.DriverReservePolicy(true), resource, func(ctx context.Context, p orgapi.Principal, dn access.Decision, in driverBooking) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		asset, err := assetPathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		command, err := (reservationRequest{OperationID: in.OperationID, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Purpose: in.Purpose}).command(asset)
		if err != nil {
			return nil, reservationMapped(err)
		}
		var result app.ReservationResult
		var replay bool
		err = service.DriverAction(ctx, p.Scope, actor, dn, true, func(db app.DriverReservations, member string) error {
			id, err := service.NewID()
			if err != nil {
				return app.ErrUnavailable
			}
			result, replay, err = db.DriverReserve(ctx, p.Scope, actor, member, id, command)
			return err
		})
		var conflict app.ReservationConflict
		if errors.As(err, &conflict) {
			return nil, orgapi.ReservationConflict
		}
		if err != nil {
			return nil, reservationMapped(err)
		}
		return reservationAck(result, replay)
	}); err != nil {
		return err
	}
	return guarded.Register(owned, ownReservations+"cancel", gateway, write, authorization, app.DriverReservePolicy(true), resource, func(ctx context.Context, p orgapi.Principal, dn access.Decision, in driverCancellation) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		asset, err := assetPathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		command, err := app.NewReservationCancel(app.ReservationActInput{AssetID: asset, ReservationID: in.ReservationID, OperationID: in.OperationID})
		if err != nil {
			return nil, reservationMapped(err)
		}
		var result app.ReservationResult
		var replay bool
		err = service.DriverAction(ctx, p.Scope, actor, dn, true, func(db app.DriverReservations, member string) error {
			var err error
			result, replay, err = db.DriverCancel(ctx, p.Scope, actor, member, command)
			return err
		})
		if err != nil {
			return nil, reservationMapped(err)
		}
		return reservationAck(result, replay)
	})
}
