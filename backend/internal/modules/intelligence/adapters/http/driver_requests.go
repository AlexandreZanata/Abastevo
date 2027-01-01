package http

import (
	"context"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type incidentStatus struct {
	IncidentID string `json:"incident_id"`
}

func (incidentStatus) Credentials() orgapi.Session { return orgapi.Session{} }

type createRequest struct {
	orgapi.Command
	IncidentID string `json:"incident_id"`
}

func registerDriverRequests(owned chi.Router, service app.Service, gateway orgapi.Gateway, authorization access.Authorization) error {
	submit := func(ctx context.Context, p orgapi.Principal, id, operation string, create bool) (any, error) {
		actor, err := managementActor(ctx)
		if err != nil {
			return nil, mappedError(err)
		}
		result, err := service.DriverRequest(ctx, p.Scope, actor, p.MembershipID, id, operation, create)
		if err != nil {
			return nil, mappedError(err)
		}
		return result, nil
	}
	read, write := app.MaintenanceRequestPolicy(), app.DriverRequestPolicy()
	if err := guarded.Register(owned, MaintenanceRequestsMinePath+"/status", gateway, readRule(read), authorization, read, ownRequestResource{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, in incidentStatus) (any, error) {
		return submit(ctx, p, in.IncidentID, "", false)
	}); err != nil {
		return err
	}
	return guarded.Register(owned, MaintenanceRequestsMinePath+"/create", gateway, writeRule(write, false), authorization, write, ownRequestResource{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, in createRequest) (any, error) {
		return submit(ctx, p, in.IncidentID, in.OperationID, true)
	})
}
