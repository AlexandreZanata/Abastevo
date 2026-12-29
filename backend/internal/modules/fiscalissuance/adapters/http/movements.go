package http

import (
	"context"
	"encoding/json"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const movementsPath = "cash/movements"

type movementsRequest struct {
	app.MovementFilter
	Cursor string `json:"cursor,omitempty"`
}

func (movementsRequest) MaxRequestBytes() int64      { return client.MaxBody }
func (movementsRequest) Credentials() orgapi.Session { return orgapi.Session{} }

func (in *movementsRequest) UnmarshalJSON(raw []byte) error {
	type plain movementsRequest
	var v plain
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &v) != nil || len(v.Cursor) > 2048 {
		return orgapi.Malformed
	}
	// Omitting a filter selects all. Reject null, empty and aliased keys
	// instead of silently broadening the result.
	fields := []string{"month"}
	if v.Status != "" {
		fields = append(fields, "status")
	}
	if v.Method != "" {
		fields = append(fields, "method")
	}
	if v.Direction != "" {
		fields = append(fields, "direction")
	}
	if err := checkFields(raw, true, placed(v.EstablishmentID, fields...)...); err != nil {
		return err
	}
	*in = movementsRequest(v)
	return nil
}

func (in movementsRequest) filter() string {
	// Only strings, serialized in field order independently of wire order.
	raw, _ := json.Marshal(in.MovementFilter)
	return string(raw)
}

func registerMovements(router chi.Router, service app.CashWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	return register(router, movementsPath, gateway, auth, app.CashPolicy(false), func(ctx context.Context, p app.Principal, in movementsRequest) (any, error) {
		cursor := cashCursor(gateway, p, movementsPath, in.filter())
		pos, err := cursor.open(in.Cursor)
		if err != nil {
			return nil, err
		}
		out, err := service.CashMovements(ctx, p, in.MovementFilter, pos)
		if err != nil {
			return nil, err
		}
		if err = cursor.seal(&out.CashPage); err != nil {
			return nil, err
		}
		return out, nil
	})
}
