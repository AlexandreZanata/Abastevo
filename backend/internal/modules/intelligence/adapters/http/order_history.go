package http

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

type orderHistoryRequest struct {
	Component   *string `json:"component_serial,omitempty"`
	Part        *string `json:"part_code,omitempty"`
	Tyre        *string `json:"tyre_serial,omitempty"`
	Limit       int     `json:"limit,omitempty"`
	Cursor      string  `json:"cursor,omitempty"`
	WorkOrderID string  `json:"work_order_id,omitempty"`
	AssetID     string  `json:"asset_id,omitempty"`
	SupplierID  string  `json:"supplier_id,omitempty"`
	State       string  `json:"state,omitempty"`
	Start       string  `json:"period_start,omitempty"`
	End         string  `json:"period_end,omitempty"`
}

func (orderHistoryRequest) Credentials() orgapi.Session { return orgapi.Session{} }
func (in *orderHistoryRequest) UnmarshalJSON(b []byte) error {
	type plain orderHistoryRequest
	return strictObject(b, (*plain)(in))
}

func orderHistory(ctx context.Context, p orgapi.Principal, gateway orgapi.Gateway, service app.Service, in orderHistoryRequest, review bool) (any, error) {
	actor, e := managementActor(ctx)
	if e != nil {
		return nil, mappedError(e)
	}
	if in.Tyre != nil || in.Part != nil || in.Component != nil {
		if review || (in.Tyre != nil && in.Part != nil) || (in.Component != nil && (in.Part != nil || in.Tyre != nil)) || in.Limit != 0 || in.Cursor+in.WorkOrderID+in.AssetID+in.SupplierID+in.State+in.Start+in.End != "" {
			return nil, orgapi.Malformed
		}
		if in.Part != nil {
			part, err := service.Part(ctx, p.Scope, actor, p.MembershipID, *in.Part)
			if err != nil {
				return nil, mappedError(err)
			}
			return map[string]any{"part": part, "data_mode": "SYNTHETIC", "work_orders": []app.WorkOrderView{}}, nil
		}
		key, serial := "tyre", in.Tyre
		if in.Component != nil {
			key, serial = "component", in.Component
		}
		tyre, err := service.TrackedComponent(ctx, p.Scope, actor, p.MembershipID, *serial, in.Tyre != nil)
		if err != nil {
			return nil, mappedError(err)
		}
		return map[string]any{key: tyre, "data_mode": "SYNTHETIC", "work_orders": []app.WorkOrderView{}}, nil
	}
	if in.Limit == 0 {
		in.Limit = 200
	}
	if in.Limit < 1 || in.Limit > 200 || in.End != "" && in.Start > in.End {
		return nil, orgapi.Malformed
	}
	for _, id := range []string{in.WorkOrderID, in.AssetID, in.SupplierID} {
		if id != "" && !audit.ValidID(id) {
			return nil, orgapi.Malformed
		}
	}
	switch in.State {
	case "", "DRAFT", "REQUESTED", "QUOTED", "APPROVED", "SCHEDULED", "IN_EXECUTION", "COMPLETED", "CLOSED", "REJECTED", "CANCELLED":
	default:
		return nil, orgapi.Malformed
	}
	for _, day := range []string{in.Start, in.End} {
		if day != "" {
			if d, e := time.Parse(time.DateOnly, day); e != nil || d.Year() < 1 {
				return nil, orgapi.Malformed
			}
		}
	}
	route := WorkOrdersListPath
	if review {
		route = WorkOrdersReviewListPath
	}
	key := in.Cursor
	in.Cursor = ""
	params, _ := json.Marshal(in)
	cursor, e := gateway.OpenCursor(p, route, string(params), key)
	if e != nil {
		return nil, e
	}
	page := app.OrderHistory{Limit: in.Limit, WorkOrderID: in.WorkOrderID, AssetID: in.AssetID, SupplierID: in.SupplierID, State: in.State, Start: in.Start, End: in.End}
	if cursor != "" {
		at, id, ok := strings.Cut(cursor, "/")
		page.BeforeAt, e = time.Parse(time.RFC3339Nano, at)
		if !ok || e != nil || !audit.ValidID(id) {
			return nil, orgapi.Malformed
		}
		page.BeforeID = id
	}
	rows, e := service.ListWorkOrders(ctx, p.Scope, actor, p.MembershipID, review, false, page)
	if e != nil {
		return nil, mappedError(e)
	}
	result := map[string]any{"data_mode": "SYNTHETIC"}
	if len(rows) > page.Limit {
		rows = rows[:page.Limit]
		last := rows[len(rows)-1]
		next, e := gateway.SealCursor(p, route, string(params), last.CreatedAt.Format(time.RFC3339Nano)+"/"+last.ID)
		if e != nil {
			return nil, e
		}
		result["next_cursor"] = next
	}
	result["work_orders"] = rows
	return result, nil
}
