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
)

var _ app.TenureRepository = (*AssetStore)(nil)

const assetTenureChangedAction = "fleet.tenure.changed"

func tenureAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: assetTenureChangedAction, TargetType: "asset"}}
}

// ChangeAssetTenure opens a period at the stated instant; the one before it
// ends there. Nothing earlier is written again.
func (s *AssetStore) ChangeAssetTenure(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, command app.TenureChange) (app.TenureResult, bool, error) {
	v, err := command.Snapshot()
	if err != nil {
		return app.TenureResult{}, false, err
	}
	if err := validCall(scope, actor, member); err != nil {
		return app.TenureResult{}, false, err
	}
	digest := command.Digest(scope)
	if s == nil || s.Pool == nil || s.Authority == nil || s.Audit == nil || digest == "" {
		return app.TenureResult{}, false, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	var result app.TenureResult
	replayed := false
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		queries := q.New(tx)
		if _, err := queries.AssetRootLock(ctx, org); err != nil {
			return err
		}
		if err := s.authorize(ctx, tx, scope, actor, member, v.AssetID, app.FleetManage); err != nil {
			return err
		}
		event := audit.Event{OperationID: v.OperationID, ActorID: actor.AccountID, Action: assetTenureChangedAction, TargetType: "asset", TargetID: v.AssetID, RequestHash: digest}
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			queries := q.New(tx)
			if _, err := queries.AssetLifecycleTarget(ctx, q.AssetLifecycleTargetParams{OrgID: org, ID: v.AssetID}); err != nil {
				return err
			}
			last, err := queries.LastAssetTenure(ctx, q.LastAssetTenureParams{OrgID: org, AssetID: v.AssetID})
			if err != nil {
				return err
			}
			if last.ID != v.Expected {
				return app.ErrConflict
			}
			at, err := txNow(ctx, queries)
			if err != nil {
				return err
			}
			if v.StartsAt != nil {
				at = *v.StartsAt
			}
			if !v.Tenure.EndsAfter(at) {
				return fleet.ErrInvalid
			}
			return queries.InsertAssetTenure(ctx, q.InsertAssetTenureParams{OrgID: org, ID: v.OperationID, AssetID: v.AssetID, Sequence: last.Sequence + 1, Kind: string(v.Tenure.Kind), SupplierID: v.Tenure.SupplierID,
				ContractReference: v.Tenure.ContractReference, StartsAt: timestamp(at), ExpectedEnd: v.Tenure.ExpectedEnd, RequestHash: digest, ActorMembershipID: member})
		})
		if errors.Is(err, audit.ErrReused) {
			return app.ErrOperationReused
		}
		if err != nil {
			return err
		}
		written, err := queries.AssetTenureByID(ctx, q.AssetTenureByIDParams{OrgID: org, ID: v.OperationID})
		if err != nil {
			return err
		}
		if written.RequestHash != digest || written.AssetID != v.AssetID {
			return app.ErrOperationReused
		}
		at, err := allocationTime(written.StartsAt)
		result = app.TenureResult{AssetID: written.AssetID, TenureID: written.ID, StartsAt: at}
		return err
	})
	if err != nil {
		return app.TenureResult{}, false, storeError(ctx, err)
	}
	return result, replayed, nil
}

func (s *AssetStore) ListAssetTenures(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member, asset string, filter app.TransferFilter) (app.TenurePage, error) {
	if filter.Validate() != nil {
		return app.TenurePage{}, fleet.ErrInvalid
	}
	var page app.TenurePage
	err := s.assetRead(ctx, scope, actor, member, asset, app.PeriodFilter{Limit: filter.Limit}, func(_ pgx.Tx, queries *q.Queries, org string, now time.Time) error {
		rows, err := queries.ListAssetTenures(ctx, q.ListAssetTenuresParams{OrgID: org, AssetID: asset, BeforeSequence: filter.Before, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		page = app.TenurePage{Tenures: []app.TenureView{}, At: now}
		for i, row := range rows {
			if i == filter.Limit {
				page.Next = page.Tenures[i-1].Sequence
				break
			}
			start, err := allocationTime(row.StartsAt)
			if err != nil {
				return err
			}
			end, err := optionalExact(row.EndsAt)
			if err != nil {
				return err
			}
			recorded, err := exactMeterTime(row.RecordedAt, 0)
			if err != nil {
				return err
			}
			page.Tenures = append(page.Tenures, app.TenureView{ID: row.ID, Sequence: row.Sequence, SupplierName: row.SupplierName, StartsAt: start, EndsAt: end, RecordedAt: recorded,
				Tenure: fleet.Tenure{Kind: fleet.TenureKind(row.Kind), SupplierID: row.SupplierID, ContractReference: row.ContractReference, ExpectedEnd: row.ExpectedEnd}})
		}
		return nil
	})
	return page, err
}
