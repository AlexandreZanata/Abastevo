package http

import (
	"context"
	"encoding/json"
	"strconv"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	stockPath     = "stock/history"
	stockReadPath = "stock/read"
)

type stockRead struct{ app.StockLookup }

func (stockRead) MaxRequestBytes() int64      { return client.MaxBody }
func (stockRead) Credentials() orgapi.Session { return orgapi.Session{} }
func (in *stockRead) UnmarshalJSON(raw []byte) error {
	var q app.StockLookup
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &q) != nil || checkFields(raw, false, placed(q.EstablishmentID, "sku")...) != nil {
		return orgapi.Malformed
	}
	in.StockLookup = q
	return nil
}

type stockHistory struct {
	SKU             string `json:"sku"`
	Revision        int64  `json:"revision"`
	Cursor          string `json:"cursor,omitempty"`
	EstablishmentID string `json:"establishment_id,omitempty"`
}

func (stockHistory) MaxRequestBytes() int64      { return client.MaxBody }
func (stockHistory) Credentials() orgapi.Session { return orgapi.Session{} }
func (in *stockHistory) UnmarshalJSON(raw []byte) error {
	type plain stockHistory
	var v plain
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &v) != nil || len(v.Cursor) > 2048 || checkFields(raw, v.Cursor != "", placed(v.EstablishmentID, "sku", "revision")...) != nil {
		return orgapi.Malformed
	}
	*in = stockHistory(v)
	return nil
}

func (in stockHistory) filter() string {
	return placeFilter("fiscal.stock.v1:"+in.SKU+":"+strconv.FormatInt(in.Revision, 10), in.EstablishmentID)
}
func (in stockHistory) query(from int64) app.StockQuery {
	return app.StockQuery{SKU: in.SKU, EstablishmentID: in.EstablishmentID, Revision: in.Revision, From: from}
}

func registerStock(router chi.Router, service app.Operations, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := register(router, stockReadPath, gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in stockRead) (any, error) {
		return service.StockRead(ctx, p, in.StockLookup)
	}); err != nil {
		return err
	}
	return register(router, stockPath, gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in stockHistory) (any, error) {
		subject := orgapi.Principal{Scope: p.Scope, MembershipID: p.Member, Actor: orgapi.Actor{AccountID: p.Actor.AccountID}}
		const route = prefix + stockPath
		token, err := gateway.OpenCursor(subject, route, in.filter(), in.Cursor)
		var from int64
		if err != nil || token != "" && json.Unmarshal([]byte(token), &from) != nil {
			return nil, orgapi.Malformed
		}
		page, err := service.StockHistory(ctx, p, in.query(from))
		if err != nil {
			return nil, err
		}
		if page.More {
			page.Cursor, err = gateway.SealCursor(subject, route, in.filter(), strconv.FormatInt(page.Next, 10))
		}
		return page, err
	})
}
