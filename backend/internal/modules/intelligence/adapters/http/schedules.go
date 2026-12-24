package http

import (
	"context"

	"github.com/go-chi/chi/v5"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// Report schedule routes (B-BR-EMP-858).
const (
	ReportSchedulesListPath = "/v1/orgs/{org_id}/reports/schedules/list"
	ReportSchedulesSavePath = "/v1/orgs/{org_id}/reports/schedules/save"
)

type scheduleSaveRequest struct {
	SchemaVersion int      `json:"schema_version"`
	OperationID   string   `json:"operation_id"`
	Revision      *int64   `json:"revision"`
	Action        string   `json:"action"`
	ScheduleID    string   `json:"schedule_id"`
	ReportKind    string   `json:"report_kind"`
	Cadence       string   `json:"cadence"`
	RecipientIDs  []string `json:"recipient_membership_ids"`
}

func (scheduleSaveRequest) Credentials() orgapi.Session { return orgapi.Session{} }
func (v scheduleSaveRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID, Revision: v.Revision}
}
func (v *scheduleSaveRequest) UnmarshalJSON(raw []byte) error {
	type plain scheduleSaveRequest
	var in plain
	if err := strictObject(raw, &in); err != nil {
		return err
	}
	*v = scheduleSaveRequest(in)
	return nil
}

// RegisterSchedules mounts the two guarded schedule routes.
func RegisterSchedules(router chi.Router, repository app.ScheduleRepository, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if router == nil || missing(repository) || missing(authorization.Source) || missing(authorization.Capabilities) || missing(authorization.Records) || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	if err := guarded.Register(owned, ReportSchedulesListPath, gateway, readRule(app.ReportSchedulePolicy(false)), authorization, app.ReportSchedulePolicy(false), orgRootResource{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, _ emptyReadRequest) (any, error) {
		actor, err := managementActor(ctx)
		if err != nil {
			return nil, mappedError(err)
		}
		list, err := repository.ListSchedules(ctx, p.Scope, actor, p.MembershipID)
		if err != nil {
			return nil, mappedError(err)
		}
		return map[string]any{"enabled": list.Enabled, "schedules": list.Schedules, "candidates": list.Candidates, "data_mode": "SYNTHETIC"}, nil
	}); err != nil {
		return err
	}
	return guarded.Register(owned, ReportSchedulesSavePath, gateway, writeRule(app.ReportScheduleStopPolicy(), false), authorization, app.ReportScheduleStopPolicy(), orgRootResource{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, in scheduleSaveRequest) (any, error) {
		actor, err := managementActor(ctx)
		if err != nil {
			return nil, mappedError(err)
		}
		schedule, replayed, err := repository.SaveSchedule(ctx, p.Scope, actor, p.MembershipID, app.ScheduleInput{
			OperationID: in.OperationID, Action: in.Action, ScheduleID: in.ScheduleID, Revision: in.Revision,
			ReportKind: in.ReportKind, Cadence: in.Cadence, RecipientIDs: in.RecipientIDs,
		})
		if err != nil {
			return nil, mappedError(err)
		}
		return map[string]any{"schedule": schedule, "replayed": replayed, "operation_id": in.OperationID, "data_mode": "SYNTHETIC"}, nil
	})
}
