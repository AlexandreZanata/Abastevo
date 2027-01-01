package http

import (
	"context"
	"time"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type caseRead struct {
	AlertID string `json:"alert_id"`
	After   string `json:"after_id"`
	Closed  bool   `json:"closed"`
	Before  int64  `json:"before_revision"`
}
type caseChange struct {
	Version     int        `json:"schema_version"`
	OperationID string     `json:"operation_id"`
	AlertID     string     `json:"alert_id"`
	Revision    int64      `json:"revision"`
	Action      string     `json:"action"`
	Due         *time.Time `json:"due_at"`
	Note        string     `json:"note"`
}

func (caseRead) Credentials() orgapi.Session   { return orgapi.Session{} }
func (caseChange) Credentials() orgapi.Session { return orgapi.Session{} }
func (v caseChange) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.Version, OperationID: v.OperationID, Revision: &v.Revision}
}
func (v *caseRead) UnmarshalJSON(raw []byte) error {
	type plain caseRead
	return strictObject(raw, (*plain)(v))
}
func (v *caseChange) UnmarshalJSON(raw []byte) error {
	type plain caseChange
	return strictObject(raw, (*plain)(v))
}

func caseResult(view app.CaseView, err error) (any, error) {
	if err != nil {
		return nil, geofenceMapped(err)
	}
	project := func(s domain.AlertCase) map[string]any {
		row := map[string]any{"revision": s.Revision, "status": s.Status}
		if s.Owner != "" {
			row["owner_membership_id"] = s.Owner
			row["due_at"] = orgtime.FormatInstant(s.Due)
		}
		return row
	}
	rows := make([]map[string]any, 0, len(view.Entries))
	for _, e := range view.Entries {
		row := project(e.State)
		row["alert_id"] = e.AlertID
		if e.Actor != "" {
			row["actor_membership_id"], row["action"], row["note"], row["recorded_at"] = e.Actor, e.Action, e.Note, orgtime.FormatInstant(e.RecordedAt)
		} else {
			row["kind"], row["trip_id"] = e.Kind, e.TripID
		}
		rows = append(rows, row)
	}
	out := map[string]any{"items": rows, "next_id": view.NextID, "next_before_revision": view.NextBefore, "replayed": view.Replayed, "data_mode": "SYNTHETIC"}
	if view.Current.Revision > 0 {
		out["current"] = project(view.Current)
	}
	return out, nil
}

func RegisterCases(router chi.Router, repo app.CaseRepository, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if missing(repo) {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	actor := func(ctx context.Context) (app.GeofenceActor, error) {
		a, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return app.GeofenceActor{}, err
		}
		return app.NewGeofenceActor(a.AccountID, a.SessionID)
	}
	readRule := orgapi.Rule{Permission: app.GeofencePermission, CompanyOnly: true, Success: 200}
	if err := guarded.Register(owned, "/v1/orgs/{org_id}/tracking/alerts/cases/read", gateway, readRule, authorization, app.GeofencePolicy(false), geofenceOrgResource{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, in caseRead) (any, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, geofenceMapped(err)
		}
		return caseResult(repo.ReadCases(ctx, p.Scope, a, decision, app.CaseQuery{AlertID: in.AlertID, After: in.After, Before: in.Before, Closed: in.Closed}))
	}); err != nil {
		return err
	}
	writeRule := orgapi.Rule{Permission: app.GeofencePermission, Write: true, Fresh: true, RequireRevision: true, CompanyOnly: true, Success: 200}
	return guarded.Register(owned, "/v1/orgs/{org_id}/tracking/alerts/cases/change", gateway, writeRule, authorization, app.GeofencePolicy(true), geofenceOrgResource{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, in caseChange) (any, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, geofenceMapped(err)
		}
		command := domain.CaseAction{Revision: in.Revision, Action: in.Action, Note: in.Note}
		if in.Due != nil {
			command.Due = in.Due.UTC()
		}
		return caseResult(repo.ChangeCase(ctx, p.Scope, a, decision, app.CaseCommand{OperationID: in.OperationID, AlertID: in.AlertID, Command: command}))
	})
}
