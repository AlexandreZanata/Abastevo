package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	DelegationPrefix     = "/v1/orgs/{org_id}/delegations"
	DelegationListPath   = DelegationPrefix + "/list"
	DelegationCreatePath = DelegationPrefix + "/create"
	DelegationRevokePath = DelegationPrefix + "/{delegation_id}/revoke"
)

type delegationCreateRequest struct {
	privateDTO
	companyRequest
	SchemaVersion int        `json:"schema_version"`
	OperationID   string     `json:"operation_id"`
	AssignmentID  string     `json:"assignment_id"`
	MembershipID  string     `json:"membership_id"`
	Role          string     `json:"role"`
	Scope         string     `json:"scope"`
	TargetID      string     `json:"target_id"`
	ValidFrom     *time.Time `json:"valid_from"`
	ValidTo       *time.Time `json:"valid_to"`
	Reason        string     `json:"reason"`
}

func (v delegationCreateRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID}
}
func (v *delegationCreateRequest) UnmarshalJSON(raw []byte) error {
	if _, err := roleObject(raw, "schema_version", "operation_id", "assignment_id", "membership_id", "role", "scope", "target_id", "valid_from", "valid_to", "reason"); err != nil {
		return err
	}
	type plain delegationCreateRequest
	return httpapi.DecodeJSON(raw, (*plain)(v))
}

type delegationRevokeRequest struct {
	privateDTO
	companyRequest
	SchemaVersion int    `json:"schema_version"`
	OperationID   string `json:"operation_id"`
	Revision      *int64 `json:"revision"`
}

func (v delegationRevokeRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID, Revision: v.Revision}
}
func (v *delegationRevokeRequest) UnmarshalJSON(raw []byte) error {
	if _, err := roleObject(raw, "schema_version", "operation_id", "revision"); err != nil {
		return err
	}
	type plain delegationRevokeRequest
	return httpapi.DecodeJSON(raw, (*plain)(v))
}

type delegationListRequest struct {
	privateDTO
	companyRequest
	Page    orgapi.Page `json:"page"`
	History bool        `json:"history"`
	Options bool        `json:"options"`
	Search  string      `json:"search"`
}

func (v *delegationListRequest) UnmarshalJSON(raw []byte) error {
	fields, err := roleObject(raw, "page", "history", "options", "search")
	if err != nil {
		return err
	}
	if page, ok := fields["page"]; ok {
		if fields, err = roleObject(page, "limit", "cursor"); err != nil {
			return err
		}
		if limit, ok := fields["limit"]; ok {
			var number int
			if json.Unmarshal(limit, &number) != nil || number < 1 || number > 100 {
				return orgapi.Malformed
			}
		}
	}
	type plain delegationListRequest
	return httpapi.DecodeJSON(raw, (*plain)(v))
}

// DelegationRecords accepts the three organization-level policies only.
type DelegationRecords struct{}

func (DelegationRecords) Check(_ context.Context, scope kernel.OrgScope, subject app.Subject, policy app.Policy, facts d.ResourceFacts, rules []d.Rule) error {
	if scope.Validate() != nil || subject.Scope() != scope || facts.Validate(scope) != nil || facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || len(rules) == 0 || !app.DelegationManagement(policy) {
		return app.ErrUnavailable
	}
	return nil
}

func delegationError(err error) error {
	switch {
	case errors.Is(err, d.ErrDelegationTooLong):
		return orgapi.DelegationValidation("valid_to", "BEYOND_MAXIMUM")
	case errors.Is(err, d.ErrDelegationSelf):
		return orgapi.DelegationValidation("membership_id", "SELF")
	case errors.Is(err, app.ErrDelegationInactive):
		return orgapi.DelegationValidation("membership_id", "NOT_ACTIVE")
	case errors.Is(err, d.ErrDelegationInvalid):
		return orgapi.ValidationFailed
	case errors.Is(err, d.ErrDelegationExceeds):
		return orgapi.Forbidden
	case errors.Is(err, d.ErrDelegationNotFound):
		return orgapi.NotFound
	case errors.Is(err, d.ErrDelegationConflict):
		return orgapi.Conflict
	}
	return roleMapError(err)
}

func delegationRule(action app.DelegationAction, revision bool, status int) orgapi.Rule {
	p := app.DelegationPolicy(action)
	return orgapi.Rule{Permission: string(p.Permission), Write: p.Effect.Write(), Fresh: p.Fresh, RequireRevision: revision, CompanyOnly: true, Success: status}
}

func instant(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

func delegationPerson(p app.DelegationPerson) map[string]any {
	return map[string]any{"membership_id": p.MembershipID, "name": p.Name}
}

func delegationView(v app.DelegationView) map[string]any {
	view := map[string]any{
		"id": v.ID, "delegator": delegationPerson(v.Delegator), "delegate": delegationPerson(v.Delegate), "role": string(v.Role), "scope_type": string(v.Scope), "scope_target": v.TargetID,
		"scope_name": v.ScopeName, "valid_from": instant(v.ValidFrom), "valid_to": instant(v.ValidTo), "reason": v.Reason, "revision": v.Revision, "state": string(v.State),
		"may_revoke": v.Endable, "created_at": instant(v.CreatedAt), "data_mode": "SYNTHETIC",
	}
	if !v.EndedAt.IsZero() {
		view["ended_at"] = instant(v.EndedAt)
	}
	return view
}

func delegationOptions(o app.DelegationOptions) map[string]any {
	sources := make([]map[string]any, 0, len(o.Sources))
	for _, s := range o.Sources {
		source := map[string]any{"assignment_id": s.AssignmentID, "role": string(s.Role), "scope_type": string(s.Scope), "scope_target": s.TargetID, "scope_name": s.ScopeName, "roles": s.Roles}
		if !s.ValidTo.IsZero() {
			source["valid_to"] = instant(s.ValidTo)
		}
		sources = append(sources, source)
	}
	people := make([]map[string]any, 0, len(o.Substitutes))
	for _, p := range o.Substitutes {
		people = append(people, delegationPerson(p))
	}
	units := make([]map[string]any, 0, len(o.Units))
	for _, u := range o.Units {
		units = append(units, map[string]any{"id": u.ID, "name": u.Name})
	}
	return map[string]any{"maximum_days": o.MaximumDays, "sources": sources, "substitutes": people, "more_substitutes": o.MoreSubstitutes, "units": units}
}

// RegisterDelegations mounts the three routes of EMP-AUTH-007. They answer for
// the member's own roles, so the resource is the organization and the store
// proves which assignment is passed or ended.
func RegisterDelegations(router chi.Router, service app.DelegationService, cookies company.Handler, gateway orgapi.Gateway, authorization app.Authorization) error {
	if !service.Enabled {
		return nil
	}
	if service.Repository == nil {
		return fmt.Errorf("orgaccess: incomplete delegation service dependencies")
	}
	owned, gateway, err := companyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	resource := app.CollectionResource{}
	result := func(r app.DelegationResult, err error) (any, error) {
		if err != nil {
			return nil, delegationError(err)
		}
		view := delegationView(r.Delegation)
		view["replayed"] = r.Replayed
		return view, nil
	}
	if err := Register(owned, DelegationCreatePath, gateway, delegationRule(app.DelegationCreate, false, 201), authorization, app.DelegationPolicy(app.DelegationCreate), resource, func(ctx context.Context, p orgapi.Principal, decision app.Decision, input delegationCreateRequest) (any, error) {
		a, err := currentCompanyActor(ctx)
		if err != nil {
			return nil, err
		}
		in := app.DelegationCreateInput{OperationID: input.OperationID, AssignmentID: input.AssignmentID, MembershipID: input.MembershipID, Role: d.Role(input.Role), Scope: d.ScopeType(input.Scope), TargetID: input.TargetID, Reason: input.Reason}
		if input.ValidFrom != nil {
			in.ValidFrom = *input.ValidFrom
		}
		if input.ValidTo != nil {
			in.ValidTo = *input.ValidTo
		}
		return result(service.Create(ctx, p.Scope, a, decision, in))
	}); err != nil {
		return err
	}
	if err := Register(owned, DelegationRevokePath, gateway, delegationRule(app.DelegationEnd, true, 200), authorization, app.DelegationPolicy(app.DelegationEnd), resource, func(ctx context.Context, p orgapi.Principal, decision app.Decision, input delegationRevokeRequest) (any, error) {
		a, err := currentCompanyActor(ctx)
		if err != nil {
			return nil, err
		}
		raw := chi.URLParamFromCtx(ctx, "delegation_id")
		if id, err := kernel.ParseOrgID(raw); err != nil || id.String() != raw {
			return nil, orgapi.NotFound
		}
		return result(service.End(ctx, p.Scope, a, decision, app.DelegationEndInput{OperationID: input.OperationID, DelegationID: raw, ExpectedRevision: *input.Revision}))
	}); err != nil {
		return err
	}
	return Register(owned, DelegationListPath, gateway, delegationRule(app.DelegationList, false, 200), authorization, app.DelegationPolicy(app.DelegationList), resource, func(ctx context.Context, p orgapi.Principal, decision app.Decision, input delegationListRequest) (any, error) {
		a, err := currentCompanyActor(ctx)
		if err != nil {
			return nil, err
		}
		page, err := input.Page.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		filter := app.DelegationFilter{History: input.History, Options: input.Options, Search: input.Search, Limit: page.Limit}
		filters := fmt.Sprintf("delegations.v1:%t:%d", input.History, page.Limit)
		if filter.AfterID, err = gateway.OpenCursor(p, DelegationListPath, filters, page.Cursor); err != nil || filter.Validate() != nil {
			return nil, orgapi.Malformed
		}
		found, err := service.List(ctx, p.Scope, a, decision, filter)
		if err != nil {
			return nil, delegationError(err)
		}
		items := make([]map[string]any, 0, len(found.Delegations))
		for _, v := range found.Delegations {
			items = append(items, delegationView(v))
		}
		next := ""
		if found.NextID != "" {
			if next, err = gateway.SealCursor(p, DelegationListPath, filters, found.NextID); err != nil {
				return nil, orgapi.Unavailable
			}
		}
		body := map[string]any{"items": items, "next_cursor": next, "at": instant(found.At), "data_mode": "SYNTHETIC"}
		if found.Options != nil {
			body["options"] = delegationOptions(*found.Options)
		}
		return body, nil
	})
}
