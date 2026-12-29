package http

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const placeField = "establishment_id"

// placed adds the optional establishment to the exact fields of a request.
func placed(establishment string, fields ...string) []string {
	if establishment == "" {
		return fields
	}
	return append(fields, placeField)
}

// placeFilter binds a cursor to the establishment it was opened for. Without
// one, the filter stays the one of the earlier contract.
func placeFilter(filter, establishment string) string {
	if establishment == "" {
		return filter
	}
	return filter + "@" + establishment
}

// spelled refuses an alias, null or empty value of an optional field. Each one
// would otherwise reach the application as an omission.
func spelled(raw []byte, names ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for key, value := range fields {
		for _, name := range names {
			if strings.EqualFold(key, name) && (key != name || bytes.Equal(value, []byte("null")) || bytes.Equal(value, []byte(`""`))) {
				return orgapi.Malformed
			}
		}
	}
	return nil
}

type establishmentList struct{}

func (establishmentList) Credentials() orgapi.Session { return orgapi.Session{} }
func (*establishmentList) UnmarshalJSON(raw []byte) error {
	if len(raw) > client.MaxBody || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) || checkFields(raw, false) != nil {
		return orgapi.Malformed
	}
	return nil
}

type establishmentDefault struct {
	orgapi.Command
	EstablishmentID string `json:"establishment_id"`
}

func (v *establishmentDefault) UnmarshalJSON(raw []byte) error {
	type plain establishmentDefault
	var parsed plain
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	if err := checkFields(raw, false, "schema_version", "operation_id", placeField); err != nil {
		return err
	}
	*v = establishmentDefault(parsed)
	return nil
}

func registerEstablishments(router chi.Router, service app.EstablishmentWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := register(router, "establishments/read", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, _ establishmentList) (any, error) {
		return service.Establishments(ctx, p)
	}); err != nil {
		return err
	}
	return register(router, "establishments/default", gateway, auth, app.Policy(true), func(ctx context.Context, p app.Principal, in establishmentDefault) (any, error) {
		again, err := service.ChooseDefault(ctx, p, in.OperationID, in.EstablishmentID)
		return receipt{in.OperationID, again}, err
	})
}
