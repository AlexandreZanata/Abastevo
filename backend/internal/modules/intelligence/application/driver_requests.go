package application

import (
	"context"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
)

func DriverRequestPolicy() access.Policy {
	p := MaintenanceRequestPolicy()
	p.Effect = access.OperationalWrite
	return p
}

type DriverRequest struct {
	IncidentID string `json:"incident_id"`
	State      string `json:"state"`
	Number     int64  `json:"number,omitempty"`
	HoldOpen   bool   `json:"hold_open"`
	Replayed   bool   `json:"replayed"`
}

// Only the incident is supplied by the driver. The server supplies all order facts.
func (s Service) DriverRequest(ctx context.Context, scope kernel.OrgScope, actor Actor, member, incident, operation string, create bool) (DriverRequest, error) {
	if !s.ready() {
		return DriverRequest{}, ErrUnavailable
	}
	if !canonicalID(incident) || create != (operation != "") || create && !canonicalID(operation) {
		return DriverRequest{}, ErrInvalid
	}
	return s.Repository.DriverRequest(ctx, scope, actor, member, incident, operation)
}
