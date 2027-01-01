package adapters

import (
	"context"
	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fleet"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"time"
)

var _ app.DriverReservations = (*AssetStore)(nil)

func driverEmployee(ctx context.Context, qry *q.Queries, org, member, asset string, now time.Time) (string, error) {
	at := timestamp(now)
	ok, err := qry.AssetAssignedAt(ctx, q.AssetAssignedAtParams{OrgID: org, MembershipID: member, AssetID: asset, At: at})
	if err != nil {
		return "", err
	}
	if !ok {
		return "", app.ErrNotFound
	}
	return qry.MemberEmployee(ctx, q.MemberEmployeeParams{OrgID: org, MembershipID: member, At: at})
}
func (s *AssetStore) DriverSchedule(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member, asset string, window fleet.ReservationWindow) (app.DriverSchedule, error) {
	out := app.DriverSchedule{AssetID: asset, Items: []app.DriverReservation{}, Free: []app.FreeWindow{}}
	if err := validCall(scope, actor, member); err != nil {
		return out, err
	}
	if _, err := fleet.NewReservationWindow(window.From, window.To); err != nil || window.To.Sub(window.From) > 48*time.Hour || !validID(asset) {
		return out, fleet.ErrInvalid
	}
	org := scope.OrgID().String()
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		authorize := func() error { return s.authorize(ctx, tx, scope, actor, member, member, app.FleetDriverRead) }
		if err := authorize(); err != nil {
			return err
		}
		db := q.New(tx)
		now, err := txNow(ctx, db)
		if err != nil {
			return err
		}
		emp, err := driverEmployee(ctx, db, org, member, asset, now)
		if err != nil {
			return err
		}
		out.EvaluatedAt = now
		own, err := db.DriverReservations(ctx, q.DriverReservationsParams{OrgID: org, AssetID: asset, AccountID: actor.AccountID, EmployeeID: emp, StartsAt: timestamp(window.From), EndsAt: timestamp(window.To)})
		if err != nil {
			return err
		}
		if len(own) > 100 {
			return app.ErrUnavailable
		}
		for _, row := range own {
			facts, err := reservationFacts(row.State, row.StartsAt, row.EndsAt, row.NoShowTolerance, row.Confirmed, row.EndedAt)
			if err != nil {
				return err
			}
			state := string(facts.StateAt(now))
			if state == "CANCELLED" && row.CancelledByOther && !row.Confirmed {
				state = "DECLINED"
			}
			out.Items = append(out.Items, app.DriverReservation{ID: row.ID, Start: facts.Window.From, End: facts.Window.To, State: state})
		}
		// The free time is what windowConflict accepts.
		hold, err := s.openHold(ctx, tx, scope, asset, now)
		if err != nil {
			return err
		}
		if hold != nil {
			return authorize()
		}
		busy, err := db.DriverBusyWindows(ctx, q.DriverBusyWindowsParams{OrgID: org, AssetID: asset, StartsAt: timestamp(window.From), EndsAt: timestamp(window.To), Evaluated: timestamp(now)})
		if err != nil {
			return err
		}
		if len(busy) > 200 {
			return app.ErrUnavailable
		}
		cursor := window.From
		if cursor.Before(now) {
			cursor = now
		}
		for _, row := range busy {
			if !row.StartsAt.Valid || !row.EndsAt.Valid {
				return app.ErrUnavailable
			}
			if cursor.Before(row.StartsAt.Time) {
				out.Free = append(out.Free, app.FreeWindow{Start: cursor, End: row.StartsAt.Time.UTC()})
			}
			if cursor.Before(row.EndsAt.Time) {
				cursor = row.EndsAt.Time.UTC()
			}
		}
		if cursor.Before(window.To) {
			out.Free = append(out.Free, app.FreeWindow{Start: cursor, End: window.To})
		}
		return authorize()
	})
	if err != nil {
		return app.DriverSchedule{}, reservationError(ctx, err)
	}
	return out, nil
}
func (s *AssetStore) DriverReserve(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member, id string, command app.ReservationRequest) (app.ReservationResult, bool, error) {
	return s.requestReservation(ctx, scope, actor, member, id, command, true)
}
func (s *AssetStore) DriverCancel(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, command app.ReservationAct) (app.ReservationResult, bool, error) {
	return s.actOnReservation(ctx, scope, actor, member, command, true)
}
