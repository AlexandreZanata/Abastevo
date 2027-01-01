package adapters

import (
	"context"
	"encoding/json"
	"errors"
	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

func (s *Store) DriverRequest(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, incident, operation string) (app.DriverRequest, error) {
	const kind = "maint.driver.create"
	create := operation != ""
	if !s.ready(create) {
		return app.DriverRequest{}, app.ErrUnavailable
	}
	policy := app.MaintenanceRequestPolicy()
	if create {
		policy = app.DriverRequestPolicy()
	}
	org := scope.OrgID().String()
	key := q.DriverRequestStatusParams{OrgID: org, IncidentID: incident, AccountID: actor.AccountID, MemberID: member}
	hash, err := app.HashRequest([]any{member, incident})
	if err != nil {
		return app.DriverRequest{}, err
	}
	out := app.DriverRequest{IncidentID: incident}
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		authorize := func() error {
			return s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, member, policy, true)
		}
		if err := authorize(); err != nil {
			return err
		}
		queries := q.New(tx)
		// Lock the immutable report identity before re-reading the order. Even two new
		// operation ids after reinstall cannot create two orders for the same fact.
		if create {
			if _, err := queries.LockDriverIncident(ctx, q.LockDriverIncidentParams(key)); err != nil {
				return err
			}
			if raw, hit, err := commandCheck(ctx, tx, org, kind, operation, hash); err != nil {
				return err
			} else if hit {
				if json.Unmarshal(raw, &out) != nil || out.IncidentID != incident {
					return app.ErrUnavailable
				}
				out.Replayed = true
				return authorize()
			}
		}
		row, err := queries.DriverRequestStatus(ctx, key)
		if err != nil {
			return err
		}
		target := row.OrderID
		out.Number, out.State, out.HoldOpen = row.Number, row.State, row.HoldOpen
		if target == "" {
			out.State = "AVAILABLE"
			if row.IncidentState == "RESOLVED" || row.IncidentState == "DISMISSED" {
				if create {
					return app.ErrConflict
				}
				out.State = "ENDED"
			}
			if create {
				target, err = s.NewID()
				if err != nil {
					return app.ErrUnavailable
				}
				n, err := queries.CreateDriverRequest(ctx, q.CreateDriverRequestParams{OrgID: org, ID: target, OperationID: operation, AssetID: row.AssetID, IncidentID: incident, Description: row.Description, MemberID: member})
				if err != nil {
					return err
				}
				if !n.Valid {
					return app.ErrUnavailable
				}
				out.State, out.Number = "REQUESTED", n.Int64
				if err = s.appendAudit(ctx, tx, scope, actor, member, "maint.workorder.updated", "workorder", target, "CREATE"); err != nil {
					return err
				}
			}
		}
		if create {
			if err := commandSave(ctx, tx, org, kind, operation, target, hash, out); err != nil {
				return err
			}
		}
		return authorize()
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.DriverRequest{}, app.ErrNotFound
	}
	return out, mapPGErr(err)
}
