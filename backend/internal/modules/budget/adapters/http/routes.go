package http

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	ListPath   = "/v1/orgs/{org_id}/budgets/lines/list"
	CreatePath = "/v1/orgs/{org_id}/budgets/lines/create"
)

type records struct{}

func (records) Resolve(_ context.Context, s kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: s.OrgID(), ID: s.OrgID().String()}, nil
}
func (records) Check(_ context.Context, s kernel.OrgScope, subject access.Subject, p access.Policy, f permissions.ResourceFacts, rules []permissions.Rule) error {
	if s.Validate() != nil || s != subject.Scope() || f.Validate(s) != nil || f.OrgID != s.OrgID() || f.ID != s.OrgID().String() || len(rules) == 0 || p != app.Policy(false) && p != app.Policy(true) {
		return access.ErrUnavailable
	}
	return nil
}

type list struct{ orgapi.Page }

func (list) Credentials() orgapi.Session { return orgapi.Session{} }
func (r *list) UnmarshalJSON(raw []byte) error {
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return orgapi.Malformed
	}
	return httpapi.DecodeJSON(raw, &r.Page)
}

type create struct {
	orgapi.Command
	app.Input
}

func Register(router chi.Router, service app.Service, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if service == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	authorization.Records = records{}
	read, write := app.Policy(false), app.Policy(true)
	if err := guarded.Register(owned, ListPath, gateway, orgapi.Rule{Permission: string(read.Permission), CompanyOnly: true, Success: 200}, authorization, read, records{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, in list) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		page, err := in.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		binding := fmt.Sprintf("budget.lines.v1:%d", page.Limit)
		after, err := gateway.OpenCursor(p, ListPath, binding, page.Cursor)
		if err != nil || after != "" && !audit.ValidID(after) {
			return nil, orgapi.Malformed
		}
		lines, next, err := service.List(ctx, p.Scope, actor, p.MembershipID, after, page.Limit)
		if err != nil {
			return nil, mapped(err)
		}
		if next != "" {
			next, err = gateway.SealCursor(p, ListPath, binding, next)
			if err != nil {
				return nil, orgapi.Unavailable
			}
		}
		return map[string]any{"lines": lines, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
	}); err != nil {
		return err
	}
	return guarded.Register(owned, CreatePath, gateway, orgapi.Rule{Permission: string(write.Permission), CompanyOnly: true, Fresh: true, Write: true, Success: 200}, authorization, write, records{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, in create) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		if in.Revision != nil {
			return nil, orgapi.Malformed
		}
		replay, err := service.Create(ctx, p.Scope, actor, p.MembershipID, in.OperationID, in.Input)
		if err != nil {
			return nil, mapped(err)
		}
		return map[string]any{"line_id": in.OperationID, "replayed": replay, "data_mode": "SYNTHETIC"}, nil
	})
}

func mapped(err error) error {
	switch {
	case errors.Is(err, d.ErrInvalid):
		return orgapi.ValidationFailed
	case errors.Is(err, org.ErrNotFound), errors.Is(err, access.ErrNoMembership):
		return orgapi.NotFound
	case errors.Is(err, app.ErrPolicyConflict):
		return orgapi.Conflict
	case errors.Is(err, audit.ErrReused):
		return orgapi.OperationReused
	case errors.Is(err, permissions.ErrPermissionDenied):
		return orgapi.MissingPermission(string(app.Policy(false).Permission))
	case errors.Is(err, org.ErrUnauthenticated), errors.Is(err, access.ErrUnauthenticated):
		return orgapi.Unauthenticated
	case errors.Is(err, access.ErrFreshAuthRequired):
		return orgapi.FreshAuthRequired
	case errors.Is(err, access.ErrOrgSuspended):
		return orgapi.OrgSuspended
	case errors.Is(err, access.ErrOrgArchived):
		return orgapi.OrgArchived
	case errors.Is(err, access.ErrSetupIncomplete):
		return orgapi.OrgSetupIncomplete
	case errors.Is(err, access.ErrEntitlementRequired), errors.Is(err, capability.ErrEntitlementRequired):
		return orgapi.EntitlementRequired
	default:
		return orgapi.Unavailable
	}
}
