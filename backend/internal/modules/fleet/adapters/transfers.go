package adapters

import (
	"context"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fleet"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var _ app.TransferRepository = (*AssetStore)(nil)

const (
	assetTransferredAction       = "fleet.asset.transferred"
	assetTransferWithdrawnAction = "fleet.asset.transfer_cancelled"
)

func transferAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: assetTransferredAction, TargetType: "asset"}, {Action: assetTransferWithdrawnAction, TargetType: "asset"}}
}

type transferCommand struct {
	asset, operation, action, digest string
	effect                           func(*q.Queries, time.Time) error
}

// transferTx proves the authority under the organization root lock and only
// then writes. The authority is not read again after the effect: moving an
// asset out of the caller's own unit ends that coverage on purpose.
func (s *AssetStore) transferTx(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, c transferCommand) (app.TransferResult, bool, error) {
	if err := validCall(scope, actor, member); err != nil {
		return app.TransferResult{}, false, err
	}
	if s == nil || s.Pool == nil || s.Authority == nil || s.Audit == nil || c.digest == "" {
		return app.TransferResult{}, false, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	var result app.TransferResult
	replayed := false
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		queries := q.New(tx)
		if _, err := queries.AssetRootLock(ctx, org); err != nil {
			return err
		}
		if err := s.authorize(ctx, tx, scope, actor, member, c.asset, app.FleetManage); err != nil {
			return err
		}
		prior, err := queries.AssetTransferByID(ctx, q.AssetTransferByIDParams{OrgID: org, OperationID: c.operation})
		if err == nil {
			hash := prior.RequestHash
			if prior.CancelOperationID == c.operation {
				hash = prior.CancelRequestHash
			}
			if hash != c.digest || prior.AssetID != c.asset {
				return app.ErrOperationReused
			}
			replayed = true
			result, err = transferResult(prior)
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		event := audit.Event{OperationID: c.operation, ActorID: actor.AccountID, Action: c.action, TargetType: "asset", TargetID: c.asset, RequestHash: c.digest}
		repeated, err := s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			queries := q.New(tx)
			if _, err := queries.AssetLifecycleTarget(ctx, q.AssetLifecycleTargetParams{OrgID: org, ID: c.asset}); err != nil {
				return err
			}
			now, err := txNow(ctx, queries)
			if err != nil {
				return err
			}
			return c.effect(queries, now)
		})
		if err != nil {
			return err
		}
		if repeated {
			return app.ErrOperationReused
		}
		written, err := queries.AssetTransferByID(ctx, q.AssetTransferByIDParams{OrgID: org, OperationID: c.operation})
		if err != nil {
			return err
		}
		result, err = transferResult(written)
		return err
	})
	if err != nil {
		return app.TransferResult{}, false, storeError(ctx, err)
	}
	return result, replayed, nil
}

func transferResult(row q.AssetTransferByIDRow) (app.TransferResult, error) {
	at, err := allocationTime(row.EffectiveAt)
	return app.TransferResult{AssetID: row.AssetID, TransferID: row.ID, EffectiveAt: at}, err
}

// TransferAsset closes the current periods at the stated instant and opens
// the next ones. The table's own triggers move the periods, so the history
// and the request can never disagree.
func (s *AssetStore) TransferAsset(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, command app.TransferCreate) (app.TransferResult, bool, error) {
	v, err := command.Snapshot()
	if err != nil {
		return app.TransferResult{}, false, err
	}
	org := scope.OrgID().String()
	return s.transferTx(ctx, scope, actor, member, transferCommand{asset: v.AssetID, operation: v.OperationID, action: assetTransferredAction, digest: command.Digest(scope), effect: func(queries *q.Queries, now time.Time) error {
		last, err := queries.LastAssetTransfer(ctx, q.LastAssetTransferParams{OrgID: org, AssetID: v.AssetID})
		if err != nil {
			return err
		}
		if last.StandingID != v.Expected {
			return app.ErrConflict
		}
		at := now
		if v.EffectiveAt != nil {
			at = *v.EffectiveAt
		}
		err = queries.InsertAssetTransfer(ctx, q.InsertAssetTransferParams{OrgID: org, ID: v.OperationID, AssetID: v.AssetID, Sequence: last.Sequence + 1, UnitID: v.UnitID, CostCentreID: v.CostCentreID,
			EffectiveAt: timestamp(at), Reason: v.Reason, RequestHash: command.Digest(scope), ActorMembershipID: member})
		// The asset was already found: a missing reference here is a destination
		// that is archived, unknown or of another organization.
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23503" {
			return fleet.ErrInvalid
		}
		return err
	}})
}

func (s *AssetStore) CancelAssetTransfer(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, command app.TransferCancel) (app.TransferResult, bool, error) {
	v, err := command.Snapshot()
	if err != nil {
		return app.TransferResult{}, false, err
	}
	org := scope.OrgID().String()
	return s.transferTx(ctx, scope, actor, member, transferCommand{asset: v.AssetID, operation: v.OperationID, action: assetTransferWithdrawnAction, digest: command.Digest(scope), effect: func(queries *q.Queries, _ time.Time) error {
		target, err := queries.AssetTransferByID(ctx, q.AssetTransferByIDParams{OrgID: org, OperationID: v.TransferID})
		if err != nil {
			return err
		}
		if target.ID != v.TransferID || target.AssetID != v.AssetID {
			return app.ErrNotFound
		}
		n, err := queries.CancelAssetTransfer(ctx, q.CancelAssetTransferParams{OperationID: v.OperationID, RequestHash: command.Digest(scope), ActorMembershipID: member, Reason: v.Reason, OrgID: org, ID: v.TransferID, AssetID: v.AssetID})
		if err != nil {
			return err
		}
		if n != 1 {
			return app.ErrConflict
		}
		return nil
	}})
}

func (s *AssetStore) ListAssetTransfers(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member, asset string, filter app.TransferFilter) (app.TransferPage, error) {
	if filter.Validate() != nil {
		return app.TransferPage{}, fleet.ErrInvalid
	}
	var page app.TransferPage
	err := s.assetRead(ctx, scope, actor, member, asset, app.PeriodFilter{Limit: filter.Limit}, func(_ pgx.Tx, queries *q.Queries, org string, now time.Time) error {
		rows, err := queries.ListAssetTransfers(ctx, q.ListAssetTransfersParams{OrgID: org, AssetID: asset, BeforeSequence: filter.Before, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		page = app.TransferPage{Transfers: []app.TransferView{}, At: now}
		for i, row := range rows {
			if i == filter.Limit {
				page.Next = page.Transfers[i-1].Sequence
				break
			}
			at, err := allocationTime(row.EffectiveAt)
			if err != nil {
				return err
			}
			recorded, err := exactMeterTime(row.RecordedAt, 0)
			if err != nil {
				return err
			}
			cancelled, err := optionalExact(row.CancelledAt)
			if err != nil {
				return err
			}
			page.Transfers = append(page.Transfers, app.TransferView{ID: row.ID, Sequence: row.Sequence, UnitID: row.UnitID, CostCentreID: row.CostCentreID, EffectiveAt: at, RecordedAt: recorded, Reason: row.Reason, CancelledAt: cancelled, CancelReason: row.CancelReason})
		}
		return nil
	})
	return page, err
}
