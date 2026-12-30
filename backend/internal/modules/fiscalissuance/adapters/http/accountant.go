package http

import (
	"bytes"
	"context"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type incomeQuery app.IncomeQuery

func (incomeQuery) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *incomeQuery) UnmarshalJSON(raw []byte) error {
	var parsed app.IncomeQuery
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	if err := checkFields(raw, false, "from", "to"); err != nil {
		return err
	}
	*v = incomeQuery(parsed)
	return nil
}

type ageingQuery struct{}

func (ageingQuery) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *ageingQuery) UnmarshalJSON(raw []byte) error {
	var parsed struct{}
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return orgapi.Malformed
	}
	return httpapi.DecodeJSON(raw, &parsed)
}

// RegisterAccountant mounts the figures of B-BR-FIS-257 and 258. The same
// figures leave as files through the export job of the company.
func RegisterAccountant(r chi.Router, service app.Accountant, cookies company.Handler, gateway orgapi.Gateway, auth access.Authorization) error {
	if service == nil || auth.Structure != nil {
		return app.ErrUnavailable
	}
	router, gateway, err := organization.CompanyEntry(r, cookies, gateway)
	if err != nil {
		return err
	}
	if err := register(router, "accountant/income", gateway, auth, app.LedgerReadPolicy(), func(ctx context.Context, p app.Principal, in incomeQuery) (any, error) {
		return service.IncomeStatement(ctx, p, app.IncomeQuery(in))
	}); err != nil {
		return err
	}
	return register(router, "accountant/ageing", gateway, auth, app.CashPolicy(false), func(ctx context.Context, p app.Principal, _ ageingQuery) (any, error) {
		return service.Ageing(ctx, p)
	})
}
