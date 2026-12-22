package http

import (
	"context"
	"fmt"
	"strconv"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const TenureChangePath = AssetPrefix + "/{asset_id}/tenures/change"
const TenureListPath = AssetPrefix + "/{asset_id}/tenures/list"

// tenureChangeRequest must say which tenure the person saw, empty when there
// was none.
type tenureChangeRequest struct {
	companyRequest
	SchemaVersion int          `json:"schema_version"`
	OperationID   string       `json:"operation_id"`
	Kind          d.TenureKind `json:"kind"`
	SupplierID    string       `json:"supplier_id"`
	Contract      string       `json:"contract_reference"`
	StartsAt      *string      `json:"starts_at"`
	ExpectedEnd   string       `json:"expected_end"`
	Expected      *string      `json:"expected_tenure_id"`
}

func (v tenureChangeRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID}
}
func (v *tenureChangeRequest) UnmarshalJSON(raw []byte) error {
	type plain tenureChangeRequest
	var input plain
	if err := decodeAsset(raw, &input); err != nil {
		return err
	}
	*v = tenureChangeRequest(input)
	return nil
}

func tenureItems(page app.TenurePage) ([]map[string]any, error) {
	if page.At.IsZero() {
		return nil, orgapi.Unavailable
	}
	items := make([]map[string]any, 0, len(page.Tenures))
	for _, v := range page.Tenures {
		if !canonical(v.ID) || v.Tenure.SupplierID != "" && !canonical(v.Tenure.SupplierID) || v.StartsAt.IsZero() || v.RecordedAt.IsZero() {
			return nil, orgapi.Unavailable
		}
		item := map[string]any{"tenure_id": v.ID, "kind": v.Tenure.Kind, "starts_at": orgtime.FormatInstant(v.StartsAt), "recorded_at": orgtime.FormatInstant(v.RecordedAt)}
		for key, value := range map[string]string{"supplier_id": v.Tenure.SupplierID, "supplier_name": v.SupplierName, "contract_reference": v.Tenure.ContractReference, "expected_end": v.Tenure.ExpectedEnd} {
			if value != "" {
				item[key] = value
			}
		}
		optionalInstant(item, "ends_at", v.EndsAt)
		items = append(items, item)
	}
	return items, nil
}

// RegisterAssetTenures exposes the EMP-FLEET-004 command (fresh
// fleet.asset.manage covering the asset) and its history (fleet.asset.read).
func RegisterAssetTenures(router chi.Router, service app.TenureService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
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
	if err := guarded.Register(owned, TenureChangePath, gateway, assetRule(true, false, 201), authorization, app.Policy(true), resource, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input tenureChangeRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		asset, err := assetPathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		at, err := wireInstant(input.StartsAt)
		if err != nil || input.Expected == nil {
			return nil, orgapi.ValidationFailed
		}
		command, err := app.NewTenureChange(app.TenureChangeInput{OperationID: input.OperationID, AssetID: asset, Expected: *input.Expected, StartsAt: at,
			Tenure: d.Tenure{Kind: input.Kind, SupplierID: input.SupplierID, ContractReference: input.Contract, ExpectedEnd: input.ExpectedEnd}})
		if err != nil {
			return nil, assetMapped(err)
		}
		result, replayed, err := service.Change(ctx, p.Scope, actor, decision, command)
		if err != nil {
			return nil, assetMapped(err)
		}
		if !canonical(result.AssetID) || !canonical(result.TenureID) || result.StartsAt.IsZero() {
			return nil, orgapi.Unavailable
		}
		return map[string]any{"asset_id": result.AssetID, "tenure_id": result.TenureID, "starts_at": orgtime.FormatInstant(result.StartsAt), "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
	}); err != nil {
		return err
	}
	return guarded.Register(owned, TenureListPath, gateway, assetRule(false, false, 200), authorization, app.Policy(false), resource, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input allocationListRequest) (any, error) {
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
		binding := fmt.Sprintf("fleet.asset.tenures.v1:%s:%d", asset, page.Limit)
		after, err := gateway.OpenCursor(p, TenureListPath, binding, page.Cursor)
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
		items, err := tenureItems(v)
		if err != nil {
			return nil, err
		}
		next := ""
		if v.Next != 0 {
			if next, err = gateway.SealCursor(p, TenureListPath, binding, strconv.FormatInt(v.Next, 10)); err != nil {
				return nil, orgapi.Unavailable
			}
		}
		return map[string]any{"items": items, "next_cursor": next, "evaluated_at": orgtime.FormatInstant(v.At)}, nil
	})
}
