// Package http serves the two held cost queues of the company panel
// (B-BR-EMP-637).
package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

// One path family per review permission.
const (
	FuelingPrefix = "/v1/orgs/{org_id}/sync/reviews/fuelings"
	ExpensePrefix = "/v1/orgs/{org_id}/sync/reviews/expenses"
	listSuffix    = "/list"
	readSuffix    = "/{review_item_id}/read"
	resolveSuffix = "/{review_item_id}/resolve"
)

func prefix(kind app.Kind) string {
	if kind == app.Fuelings {
		return FuelingPrefix
	}
	return ExpensePrefix
}

// Records accepts only the review policies of the two queues.
type Records struct{}

func (Records) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	known := false
	for _, kind := range []app.Kind{app.Fuelings, app.Expenses} {
		known = known || policy == kind.Policy(false) || policy == kind.Policy(true)
	}
	if !known || scope.Validate() != nil || subject.Scope() != scope || facts.Validate(scope) != nil || facts.OrgID != scope.OrgID() || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

// queueRoot is the organization itself: only an organization grant covers a
// list. item is one path item; its structure comes from the server.
type queueRoot struct{}
type item struct{}

func (queueRoot) Resolve(_ context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	if scope.Validate() != nil {
		return permissions.ResourceFacts{}, access.ErrUnavailable
	}
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}, nil
}

func (item) Resolve(ctx context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	if scope.Validate() != nil {
		return permissions.ResourceFacts{}, access.ErrUnavailable
	}
	id, err := pathID(ctx)
	if err != nil {
		return permissions.ResourceFacts{}, err
	}
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: id}, nil
}

func pathID(ctx context.Context) (string, error) {
	raw := chi.URLParamFromCtx(ctx, "review_item_id")
	id, err := kernel.ParseOrgID(raw)
	if err != nil || id.String() != raw {
		return "", orgapi.NotFound
	}
	return raw, nil
}

type companyRequest struct{}

func (companyRequest) Credentials() orgapi.Session { return orgapi.Session{} }

type readRequest struct{ companyRequest }

type listRequest struct {
	companyRequest
	orgapi.Page
	State string `json:"state,omitempty"`
}

type resolveRequest struct {
	companyRequest
	SchemaVersion int    `json:"schema_version"`
	OperationID   string `json:"operation_id"`
	Revision      *int64 `json:"revision"`
	Decision      string `json:"decision"`
	Reason        string `json:"reason,omitempty"`
}

func (v resolveRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID, Revision: v.Revision}
}

func rule(kind app.Kind, write bool) orgapi.Rule {
	policy := kind.Policy(write)
	return orgapi.Rule{Permission: string(policy.Permission), Write: write, Fresh: policy.Fresh, RequireRevision: write, CompanyOnly: true, Success: 200}
}

func optional[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

func number(v *int64) any {
	if v == nil {
		return nil
	}
	return strconv.FormatInt(*v, 10)
}

func word(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func person(p app.Person) map[string]any {
	return map[string]any{"employee_id": p.EmployeeID, "display_name": p.Name}
}

// project is the reviewer's view of one item. Money is in centavos and
// quantity in thousandths, both as decimal text.
func project(kind app.Kind, v app.View) (map[string]any, error) {
	if v.Validate(kind) != nil {
		return nil, orgapi.Unavailable
	}
	c := v.Cost
	cost := map[string]any{"entity_id": c.EntityID, "product": word(c.Product), "unit": word(c.Unit), "quantity_milli": number(c.Quantity), "paid_centavos": number(c.Paid),
		"company_centavos": number(c.Company), "fill": word(c.Fill), "payment_method": word(c.Payment), "payer": word(c.Payer), "category": word(c.Category),
		"place_name": optional(c.PlaceName), "missing_reading_reason": optional(c.MissingReason), "expected_revision": optional(c.Revision), "reason": optional(c.Reason), "reading": nil}
	if c.Reading != nil {
		cost["reading"] = map[string]any{"kind": c.Reading.Kind, "value": strconv.FormatInt(c.Reading.Value, 10)}
	}
	out := map[string]any{"review_item_id": v.ReviewItemID, "operation_id": v.OperationID, "operation_type": v.OperationType, "payload_digest": v.PayloadDigest, "code": v.Code,
		"state": v.State, "revision": v.Revision, "occurred_at": orgtime.FormatInstant(v.Declared.OccurredAt), "entry_zone": v.Declared.EntryZone,
		"received_at": orgtime.FormatInstant(v.ReceivedAt), "expires_at": orgtime.FormatInstant(v.ExpiresAt), "asset_id": v.AssetID, "asset_label": v.AssetLabel,
		"author": person(v.Author), "responsible": nil, "own_item": v.Own, "blocked_reason": word(v.Blocked), "cost": cost, "trip": nil, "resolution": nil}
	if v.Responsible != nil {
		out["responsible"] = person(*v.Responsible)
	}
	if v.Trip != nil {
		out["trip"] = map[string]any{"trip_id": v.Trip.TripID, "linkable": v.Trip.Linkable}
	}
	if v.Resolution != nil {
		out["resolution"] = json.RawMessage(v.Resolution.CanonicalBytes())
	}
	return out, nil
}

func mapped(err error) error {
	var denied *permissions.PermissionDenial
	if errors.As(err, &denied) {
		return orgapi.MissingPermission(string(denied.Permission()))
	}
	if code, ok := orgapi.Registered(err); ok {
		return code
	}
	for _, pair := range []struct {
		source error
		code   orgapi.Code
	}{
		{review.ErrSelfApproval, orgapi.SelfApproval}, {review.ErrConflict, orgapi.Conflict},
		{review.ErrReasonRequired, orgapi.ValidationFailed}, {review.ErrInvalid, orgapi.ValidationFailed},
		{app.ErrNotFound, orgapi.NotFound}, {app.ErrUnauthorized, orgapi.Unauthenticated}, {app.ErrOperationReused, orgapi.OperationReused},
		{access.ErrNoMembership, orgapi.NotFound}, {access.ErrNotFound, orgapi.NotFound}, {access.ErrUnauthenticated, orgapi.Unauthenticated},
		{access.ErrFreshAuthRequired, orgapi.FreshAuthRequired}, {access.ErrMembershipSuspended, orgapi.MembershipSuspended}, {access.ErrOrgSuspended, orgapi.OrgSuspended},
		{access.ErrOrgArchived, orgapi.OrgArchived}, {access.ErrSetupIncomplete, orgapi.OrgSetupIncomplete}, {access.ErrEntitlementRequired, orgapi.EntitlementRequired},
	} {
		if errors.Is(err, pair.source) {
			return pair.code
		}
	}
	return orgapi.Unavailable
}

func currentActor(ctx context.Context) (app.Actor, error) {
	actor, err := organization.CurrentCompanyActor(ctx)
	if err != nil {
		return app.Actor{}, err
	}
	return app.Actor{AccountID: actor.AccountID, SessionID: actor.SessionID}, nil
}

func missing(port any) bool {
	v := reflect.ValueOf(port)
	return !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil()
}

// Register mounts the list, the read and the resolution of both queues.
func Register(router chi.Router, service app.Service, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if !service.Enabled {
		return nil
	}
	if router == nil || missing(service.Repository) || missing(authorization.Source) || missing(authorization.Capabilities) || missing(authorization.Records) || missing(authorization.Structure) || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	for _, kind := range []app.Kind{app.Fuelings, app.Expenses} {
		if err := register(owned, service, kind, gateway, authorization); err != nil {
			return err
		}
	}
	return nil
}

func register(router chi.Router, service app.Service, kind app.Kind, gateway orgapi.Gateway, authorization access.Authorization) error {
	listPath := prefix(kind) + listSuffix
	if err := guarded.Register(router, listPath, gateway, rule(kind, false), authorization, kind.Policy(false), queueRoot{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input listRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		page, err := input.Page.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		binding := fmt.Sprintf("heldcost.queue.v1:%s:%s:%d", kind, input.State, page.Limit)
		filter := app.Filter{State: input.State, Limit: page.Limit}
		if filter.AfterID, err = gateway.OpenCursor(p, listPath, binding, page.Cursor); err != nil || filter.Validate() != nil {
			return nil, orgapi.Malformed
		}
		result, err := service.List(ctx, p.Scope, kind, actor, decision, filter)
		if err != nil {
			return nil, mapped(err)
		}
		items := make([]map[string]any, 0, len(result.Items))
		for _, v := range result.Items {
			projected, err := project(kind, v)
			if err != nil {
				return nil, err
			}
			items = append(items, projected)
		}
		next := ""
		if result.NextID != "" {
			if next, err = gateway.SealCursor(p, listPath, binding, result.NextID); err != nil {
				return nil, orgapi.Unavailable
			}
		}
		return map[string]any{"items": items, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
	}); err != nil {
		return err
	}
	if err := guarded.Register(router, prefix(kind)+readSuffix, gateway, rule(kind, false), authorization, kind.Policy(false), item{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, _ readRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		id, err := pathID(ctx)
		if err != nil {
			return nil, err
		}
		view, err := service.Read(ctx, p.Scope, kind, actor, decision, id)
		if err != nil {
			return nil, mapped(err)
		}
		out, err := project(kind, view)
		if err != nil {
			return nil, err
		}
		out["data_mode"] = "SYNTHETIC"
		return out, nil
	}); err != nil {
		return err
	}
	return guarded.Register(router, prefix(kind)+resolveSuffix, gateway, rule(kind, true), authorization, kind.Policy(true), item{}, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input resolveRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		id, err := pathID(ctx)
		if err != nil {
			return nil, err
		}
		if input.SchemaVersion != 1 || input.Revision == nil {
			return nil, orgapi.Malformed
		}
		command, err := app.NewDecision(app.DecisionInput{OperationID: input.OperationID, ReviewItemID: id, ExpectedRevision: *input.Revision, Decision: app.DecisionKind(input.Decision), Reason: input.Reason})
		if err != nil {
			return nil, mapped(err)
		}
		result, replayed, err := service.Resolve(ctx, p.Scope, kind, actor, decision, command)
		if err != nil {
			return nil, mapped(err)
		}
		return map[string]any{"resolution": json.RawMessage(result.CanonicalBytes()), "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
	})
}
