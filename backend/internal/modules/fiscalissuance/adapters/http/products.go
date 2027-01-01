package http

import (
	"bytes"
	"context"
	"encoding/json"
	"unicode/utf8"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type productRead app.ProductLookup

func (productRead) Credentials() orgapi.Session { return orgapi.Session{} }
func (productRead) MaxRequestBytes() int64      { return client.MaxBody }
func (v *productRead) UnmarshalJSON(raw []byte) error {
	var lookup app.ProductLookup
	if len(raw) > client.MaxBody || !utf8.Valid(raw) || httpapi.DecodeJSON(raw, &lookup) != nil ||
		(checkFields(raw, false, "sku") != nil && checkFields(raw, false, "draft_id") != nil) {
		return orgapi.Malformed
	}
	*v = productRead(lookup)
	return nil
}

type productSave struct {
	orgapi.Command
	app.ProductInput
}

func (productSave) MaxRequestBytes() int64 { return client.MaxBody }

func (v *productSave) UnmarshalJSON(raw []byte) error {
	type wire productSave
	var input wire
	if len(raw) > client.MaxBody || !utf8.Valid(raw) || httpapi.DecodeJSON(raw, &input) != nil ||
		checkFields(raw, false, "schema_version", "operation_id", "sku", "expected_revision", "profile") != nil {
		return orgapi.Malformed
	}
	// Only an empty CEST may represent an omitted classification element.
	// Require all five keys even when a code is intentionally absent.
	var obj struct {
		Profile map[string]json.RawMessage `json:"profile"`
	}
	if json.Unmarshal(raw, &obj) != nil || len(obj.Profile) != 5 {
		return orgapi.Malformed
	}
	for _, key := range []string{"description", "ncm", "origin", "gtin", "cest"} {
		if obj.Profile[key] == nil || bytes.Equal(obj.Profile[key], []byte("null")) {
			return orgapi.Malformed
		}
	}
	*v = productSave(input)
	return nil
}

func registerProducts(router chi.Router, service app.ProductWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := register(router, "products/read", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in productRead) (any, error) {
		return service.ReadProduct(ctx, p, app.ProductLookup(in))
	}); err != nil {
		return err
	}
	return register(router, "products/save", gateway, auth, app.Policy(true), func(ctx context.Context, p app.Principal, in productSave) (any, error) {
		again, err := service.SaveProduct(ctx, p, in.OperationID, in.ProductInput)
		return receipt{in.OperationID, again}, err
	})
}
