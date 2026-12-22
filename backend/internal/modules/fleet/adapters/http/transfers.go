package http

import (
	"context"
	"fmt"
	"strconv"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const TransferCreatePath = AssetPrefix + "/{asset_id}/transfers/create"
const TransferCancelPath = AssetPrefix + "/{asset_id}/transfers/{transfer_id}/cancel"
const TransferListPath = AssetPrefix + "/{asset_id}/transfers/list"

// transferCreateRequest states the whole destination. The cost centre and the
// expected transfer must be present, and empty when there is none: a missing
// field never quietly removes a cost centre.
type transferCreateRequest struct {
	companyRequest
	SchemaVersion int     `json:"schema_version"`
	OperationID   string  `json:"operation_id"`
	UnitID        string  `json:"unit_id"`
	CostCentreID  *string `json:"cost_centre_id"`
	EffectiveAt   *string `json:"effective_at"`
	Reason        string  `json:"reason"`
	Expected      *string `json:"expected_transfer_id"`
}

func (v transferCreateRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID}
}
func (v *transferCreateRequest) UnmarshalJSON(raw []byte) error {
	type plain transferCreateRequest
	var input plain
	if err := decodeAsset(raw, &input); err != nil {
		return err
	}
	*v = transferCreateRequest(input)
	return nil
}

type transferCancelRequest struct {
	companyRequest
	SchemaVersion int     `json:"schema_version"`
	OperationID   string  `json:"operation_id"`
	Reason        *string `json:"reason"`
}

func (v transferCancelRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID}
}
func (v *transferCancelRequest) UnmarshalJSON(raw []byte) error {
	type plain transferCancelRequest
	var input plain
	if err := decodeAsset(raw, &input); err != nil {
		return err
	}
	*v = transferCancelRequest(input)
	return nil
}

func transferAck(result app.TransferResult, replayed bool) (map[string]any, error) {
	if !canonical(result.AssetID) || !canonical(result.TransferID) || result.EffectiveAt.IsZero() {
		return nil, orgapi.Unavailable
	}
	return map[string]any{"asset_id": result.AssetID, "transfer_id": result.TransferID, "effective_at": orgtime.FormatInstant(result.EffectiveAt), "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
}

func transferItems(page app.TransferPage) ([]map[string]any, error) {
	if page.At.IsZero() {
		return nil, orgapi.Unavailable
	}
	items := make([]map[string]any, 0, len(page.Transfers))
	for _, v := range page.Transfers {
		if !canonical(v.ID) || !canonical(v.UnitID) || v.CostCentreID != "" && !canonical(v.CostCentreID) || v.EffectiveAt.IsZero() || v.RecordedAt.IsZero() {
			return nil, orgapi.Unavailable
		}
		item := map[string]any{"transfer_id": v.ID, "unit_id": v.UnitID, "effective_at": orgtime.FormatInstant(v.EffectiveAt), "reason": v.Reason, "state": v.StateAt(page.At), "recorded_at": orgtime.FormatInstant(v.RecordedAt)}
		if v.CostCentreID != "" {
			item["cost_centre_id"] = v.CostCentreID
		}
		optionalInstant(item, "cancelled_at", v.CancelledAt)
		if v.CancelReason != "" {
			item["cancel_reason"] = v.CancelReason
		}
		items = append(items, item)
	}
	return items, nil
}

// RegisterAssetTransfers exposes the EMP-FLEET-008 commands (fresh
// fleet.asset.manage covering the asset where it is now) and the list
// (current fleet.asset.read covering the asset).
func RegisterAssetTransfers(router chi.Router, service app.TransferService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if !service.Enabled {
		return nil
	}
	if router == nil || missing(service.Repository) || missing(authorization.Source) || missing(authorization.Capabilities) || missing(authorization.Records) || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	resource := assetResource{}
	if err := guarded.Register(owned, TransferCreatePath, gateway, assetRule(true, false, 201), authorization, app.Policy(true), resource, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input transferCreateRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		asset, err := assetPathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		if input.CostCentreID == nil || input.Expected == nil {
			return nil, orgapi.ValidationFailed
		}
		at, err := wireInstant(input.EffectiveAt)
		if err != nil {
			return nil, orgapi.ValidationFailed
		}
		command, err := app.NewTransferCreate(app.TransferCreateInput{OperationID: input.OperationID, AssetID: asset, UnitID: input.UnitID, CostCentreID: *input.CostCentreID, EffectiveAt: at, Reason: input.Reason, Expected: *input.Expected})
		if err != nil {
			return nil, assetMapped(err)
		}
		result, replayed, err := service.Create(ctx, p.Scope, actor, decision, command)
		if err != nil {
			return nil, assetMapped(err)
		}
		return transferAck(result, replayed)
	}); err != nil {
		return err
	}
	if err := guarded.Register(owned, TransferCancelPath, gateway, assetRule(true, false, 200), authorization, app.Policy(true), resource, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input transferCancelRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		asset, err := assetPathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		transfer, err := pathID(ctx, "transfer_id")
		if err != nil {
			return nil, err
		}
		reason := ""
		if input.Reason != nil {
			if reason = *input.Reason; reason == "" {
				return nil, orgapi.ValidationFailed
			}
		}
		command, err := app.NewTransferCancel(app.TransferCancelInput{OperationID: input.OperationID, AssetID: asset, TransferID: transfer, Reason: reason})
		if err != nil {
			return nil, assetMapped(err)
		}
		result, replayed, err := service.Cancel(ctx, p.Scope, actor, decision, command)
		if err != nil {
			return nil, assetMapped(err)
		}
		return transferAck(result, replayed)
	}); err != nil {
		return err
	}
	return guarded.Register(owned, TransferListPath, gateway, assetRule(false, false, 200), authorization, app.Policy(false), resource, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input allocationListRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		asset, err := assetPathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		page, err := input.Page.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		binding := fmt.Sprintf("fleet.asset.transfers.v1:%s:%d", asset, page.Limit)
		after, err := gateway.OpenCursor(p, TransferListPath, binding, page.Cursor)
		if err != nil {
			return nil, orgapi.Malformed
		}
		filter := app.TransferFilter{Limit: page.Limit}
		if after != "" {
			if filter.Before, err = strconv.ParseInt(after, 10, 64); err != nil || filter.Before < 1 || strconv.FormatInt(filter.Before, 10) != after {
				return nil, orgapi.Malformed
			}
		}
		v, err := service.List(ctx, p.Scope, actor, decision, asset, filter)
		if err != nil {
			return nil, assetMapped(err)
		}
		items, err := transferItems(v)
		if err != nil {
			return nil, err
		}
		next := ""
		if v.Next != 0 {
			if next, err = gateway.SealCursor(p, TransferListPath, binding, strconv.FormatInt(v.Next, 10)); err != nil {
				return nil, orgapi.Unavailable
			}
		}
		return map[string]any{"items": items, "next_cursor": next, "evaluated_at": orgtime.FormatInstant(v.At)}, nil
	})
}
