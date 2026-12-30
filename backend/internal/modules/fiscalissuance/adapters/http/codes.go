package http

import (
	"context"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

// The query travels in the body, so it stays out of URLs and access logs.
type codeSearch app.CodeQuery

func (codeSearch) Credentials() orgapi.Session { return orgapi.Session{} }
func (codeSearch) MaxRequestBytes() int64      { return 1024 }
func (v *codeSearch) UnmarshalJSON(raw []byte) error {
	var parsed app.CodeQuery
	if httpapi.DecodeJSON(raw, &parsed) != nil || checkFields(raw, false, "table", "query") != nil {
		return orgapi.Malformed
	}
	*v = codeSearch(parsed)
	return nil
}

func registerCodes(router chi.Router, service app.CodeWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	return register(router, "codes/search", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in codeSearch) (any, error) {
		return service.SearchCodes(ctx, p, app.CodeQuery(in))
	})
}
