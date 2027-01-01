package http

import (
	"bytes"
	"context"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type clientList struct {
	IncludeActivity bool `json:"include_activity,omitempty"`
}

func (v *clientList) UnmarshalJSON(raw []byte) error {
	type plain clientList
	var parsed plain
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) || httpapi.DecodeJSON(raw, &parsed) != nil ||
		(checkFields(raw, false) != nil && checkFields(raw, false, "include_activity") != nil) {
		return orgapi.Malformed
	}
	*v = clientList(parsed)
	return nil
}

func (clientList) Credentials() orgapi.Session { return orgapi.Session{} }

type clientGrant struct {
	orgapi.Command
	app.ClientGrant
}

func (v *clientGrant) UnmarshalJSON(raw []byte) error {
	type plain clientGrant
	if err := httpapi.DecodeJSON(raw, (*plain)(v)); err != nil {
		return err
	}
	fields := []string{"schema_version", "operation_id", "public_key", "scopes", "days"}
	if len(v.Establishments) > 0 {
		fields = append(fields, "establishment_ids")
	}
	return checkFields(raw, false, fields...)
}

type clientRevoke struct {
	orgapi.Command
	ClientID string `json:"client_id"`
}

func (v *clientRevoke) UnmarshalJSON(raw []byte) error {
	type plain clientRevoke
	if err := httpapi.DecodeJSON(raw, (*plain)(v)); err != nil {
		return err
	}
	return checkFields(raw, false, "schema_version", "operation_id", "client_id")
}

func registerClients(router chi.Router, service app.ClientWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := register(router, "clients/list", gateway, auth, app.ClientPolicy("list"), func(ctx context.Context, p app.Principal, input clientList) (any, error) {
		out, err := service.Clients(ctx, p)
		if !input.IncludeActivity {
			out.Activity = nil
		}
		return out, err
	}); err != nil {
		return err
	}
	if err := register(router, "clients/grant", gateway, auth, app.ClientPolicy("grant"), func(ctx context.Context, p app.Principal, in clientGrant) (any, error) {
		again, err := service.Grant(ctx, p, in.OperationID, in.ClientGrant)
		return receipt{in.OperationID, again}, err
	}); err != nil {
		return err
	}
	return register(router, "clients/revoke", gateway, auth, app.ClientPolicy("revoke"), func(ctx context.Context, p app.Principal, in clientRevoke) (any, error) {
		again, err := service.Revoke(ctx, p, in.OperationID, in.ClientID)
		return receipt{in.OperationID, again}, err
	})
}
