package adapters

import (
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	auditapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	capapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pilotSwitch is the capability store's operator port.
type pilotSwitch interface {
	EnableTx(ctx context.Context, tx pgx.Tx, runner auditapp.TransactionRunner, scope kernel.OrgScope, actor capapp.Actor, operationID, code string, admit func(context.Context) error) (int64, error)
}

// PilotApprovalStore reads the companies waiting for approval from the
// platform index and opens one of them (B-BR-EMP-647..648).
type PilotApprovalStore struct {
	Pool   *pgxpool.Pool
	Audit  auditapp.TransactionRunner
	Switch pilotSwitch
}

var _ app.PilotApprovalRepository = (*PilotApprovalStore)(nil)

const pilotCapability = "organizations"

func (s *PilotApprovalStore) WaitingPilots(ctx context.Context) ([]app.WaitingPilot, bool, error) {
	if s == nil || s.Pool == nil {
		return nil, false, app.ErrUnavailable
	}
	items := []app.WaitingPilot{}
	more := false
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := q.New(tx)
		rows, err := queries.ListWaitingPilots(ctx, app.WaitingPilotLimit+1)
		if err != nil {
			return err
		}
		if more = len(rows) > app.WaitingPilotLimit; more {
			rows = rows[:app.WaitingPilotLimit]
		}
		for _, row := range rows {
			if _, err := tx.Exec(ctx, `SELECT set_config('anpfuel.org_id',$1,true)`, row.OrgID); err != nil {
				return err
			}
			root, err := queries.WaitingPilotName(ctx, row.OrgID)
			if errors.Is(err, pgx.ErrNoRows) {
				continue // activated, closed or approved since the listing
			}
			if err != nil {
				return err
			}
			items = append(items, app.WaitingPilot{OrganizationID: row.OrgID, Name: root.DisplayName, Revision: root.Revision, RequestedAt: row.RequestedAt.Time.UTC()})
		}
		return nil
	})
	if err != nil {
		return nil, false, suspensionError(ctx, err)
	}
	return items, more, nil
}

func (s *PilotApprovalStore) ApprovePilotTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, sessionID, operationID string, revision int64) (int64, error) {
	if s == nil || s.Audit == nil || s.Switch == nil || tx == nil {
		return 0, app.ErrUnavailable
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('anpfuel.org_id',$1,true)`, scope.OrgID().String()); err != nil {
		return 0, app.ErrUnavailable
	}
	// The platform operator has no company account: the company audit names the
	// administrative session, which the platform audit links to the reason.
	capability, err := s.Switch.EnableTx(ctx, tx, s.Audit, scope, capapp.Actor{AccountID: sessionID}, operationID, pilotCapability, func(ctx context.Context) error {
		current, err := q.New(tx).LockWaitingPilot(ctx, scope.OrgID().String())
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return app.ErrNotFound
		case err != nil:
			return app.ErrUnavailable
		case current != revision:
			return d.ErrConflict
		}
		return nil
	})
	if errors.Is(err, capapp.ErrConflict) {
		return 0, d.ErrConflict
	}
	return capability, suspensionError(ctx, err)
}
