package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	budgetweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/adapters/http"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	prefix         = "/v1/orgs/{org_id}/expenses"
	ListReviewPath = prefix + "/review/list"
	ReadReviewPath = prefix + "/{expense_id}/review/read"
	DecidePath     = prefix + "/{expense_id}/review/decide"
	OwnListPath    = prefix + "/mine/list"
	OwnReadPath    = prefix + "/{expense_id}/mine/read"
	ResubmitPath   = prefix + "/{expense_id}/mine/resubmit"
)

type reviewRecords struct {
	action app.ReviewAction
	list   bool
}

func (r reviewRecords) Resolve(ctx context.Context, scope kernel.OrgScope, subject access.Subject) (permissions.ResourceFacts, error) {
	facts := permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	if r.action.Own() {
		facts.ID, facts.AssignedTo = subject.MembershipID(), subject.MembershipID()
	} else if !r.list {
		facts.ID = chi.URLParamFromCtx(ctx, "expense_id")
		if !audit.ValidID(facts.ID) {
			return permissions.ResourceFacts{}, access.ErrNotFound
		}
	} else {
		facts.Collection = true
	}
	return facts, nil
}

func (r reviewRecords) Check(ctx context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	expected, err := r.Resolve(ctx, scope, subject)
	if err != nil || scope.Validate() != nil || scope != subject.Scope() || facts.Validate(scope) != nil || policy != app.ReviewPolicy(r.action) ||
		facts.OrgID != scope.OrgID() || facts.ID != expected.ID || facts.AssignedTo != expected.AssignedTo || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

type readRequest struct{}

func (readRequest) Credentials() orgapi.Session { return orgapi.Session{} }
func (r *readRequest) UnmarshalJSON(raw []byte) error {
	type plain readRequest
	return readObject(raw, (*plain)(r))
}

// ownReadRequest asks for the approved amount by name: the installed apps
// refuse an answer with a field they do not know (B-BR-EMP-754).
type ownReadRequest struct {
	IncludeApproved bool `json:"include_approved_amount,omitempty"`
}

func (ownReadRequest) Credentials() orgapi.Session { return orgapi.Session{} }
func (r *ownReadRequest) UnmarshalJSON(raw []byte) error {
	type plain ownReadRequest
	return readObject(raw, (*plain)(r))
}

func readObject(raw []byte, into any) error {
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return orgapi.Malformed
	}
	return httpapi.DecodeJSON(raw, into)
}

type listRequest struct {
	orgapi.Page
	History json.RawMessage `json:"history,omitempty"`
	State   review.State    `json:"state,omitempty"`
	TripID  string          `json:"trip_id,omitempty"`
}

func (listRequest) Credentials() orgapi.Session { return orgapi.Session{} }
func (r *listRequest) UnmarshalJSON(raw []byte) error {
	type plain listRequest
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return orgapi.Malformed
	}
	if err := httpapi.DecodeJSON(raw, (*plain)(r)); err != nil {
		return err
	}
	switch string(r.History) {
	case "", "false", "true":
		return nil
	}
	return orgapi.Malformed
}

type decisionRequest struct {
	orgapi.Command
	Decision review.Kind    `json:"decision"`
	Reason   string         `json:"reason,omitempty"`
	Approved approvedAmount `json:"approved_company_centavos,omitempty"`
	// Exception passes budget lines (B-BR-EMP-791).
	Exception budgetweb.ExceptionRequest `json:"budget_exception"`
}

// approvedAmount refuses null and an empty text, which would otherwise read as
// an approval in full.
type approvedAmount string

func (a *approvedAmount) UnmarshalJSON(raw []byte) error {
	var value *string
	if err := json.Unmarshal(raw, &value); err != nil || value == nil || *value == "" {
		return orgapi.Malformed
	}
	*a = approvedAmount(*value)
	return nil
}

type correctionRequest struct {
	orgapi.Command
	app.Amounts
}
type result struct {
	app.ReviewStatus
	Replayed bool `json:"replayed"`
}

func RegisterReview(router chi.Router, service app.ReviewService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if service == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	for _, route := range []struct {
		action app.ReviewAction
		list   string
	}{{app.ReviewRead, ListReviewPath}, {app.OwnRead, OwnListPath}} {
		if err := register(owned, route.list, gateway, authorization, route.action,
			func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ string, input listRequest) (any, error) {
				page, err := input.Normalize()
				if err != nil {
					return nil, orgapi.Malformed
				}
				history := string(input.History) == "true"
				if route.action.Own() && (input.State != "" || input.TripID != "") || input.TripID != "" && !audit.ValidID(input.TripID) {
					return nil, orgapi.Malformed
				}
				switch input.State {
				case "", review.Submitted, review.InReview, review.Returned, review.Approved, review.Rejected:
				default:
					return nil, orgapi.Malformed
				}
				binding := fmt.Sprintf("expense.review.v1:%d:%t", page.Limit, history)
				if input.State != "" || input.TripID != "" {
					binding += fmt.Sprintf(":%s:%s", input.State, input.TripID)
				}
				after, err := gateway.OpenCursor(p, route.list, binding, page.Cursor)
				if err != nil || after != "" && !audit.ValidID(after) {
					return nil, orgapi.Malformed
				}
				response, err := service.ListReviews(ctx, p.Scope, actor, p.MembershipID, route.action, app.ReviewFilter{AfterID: after, Limit: page.Limit, History: history, State: input.State, TripID: input.TripID})
				if err != nil {
					return nil, mapError(err, route.action)
				}
				var next string
				if response.NextID != "" {
					next, err = gateway.SealCursor(p, route.list, binding, response.NextID)
					if err != nil {
						return nil, orgapi.Unavailable
					}
				}
				return map[string]any{"items": response.Items, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
			}); err != nil {
			return err
		}
	}
	if err := register(owned, ReadReviewPath, gateway, authorization, app.ReviewRead,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ readRequest) (any, error) {
			view, err := service.ReadReview(ctx, p.Scope, actor, p.MembershipID, app.ReviewRead, id)
			return view, mapError(err, app.ReviewRead)
		}); err != nil {
		return err
	}
	if err := register(owned, OwnReadPath, gateway, authorization, app.OwnRead,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, req ownReadRequest) (any, error) {
			view, err := service.ReadReview(ctx, p.Scope, actor, p.MembershipID, app.OwnRead, id)
			if !req.IncludeApproved {
				view.Approved = ""
				for i := range view.History {
					view.History[i].Approved = ""
				}
			}
			return view, mapError(err, app.OwnRead)
		}); err != nil {
		return err
	}
	if err := register(owned, DecidePath, gateway, authorization, app.ReviewDecide,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, req decisionRequest) (any, error) {
			status, replayed, err := service.WriteReview(ctx, p.Scope, actor, p.MembershipID, app.ReviewDecide, id, req.OperationID, app.ReviewInput{
				Decision: req.Decision, ExpectedSequence: *req.Revision, Reason: req.Reason, Approved: string(req.Approved), Exception: req.Exception.Value(),
			})
			return result{status, replayed}, mapError(err, app.ReviewDecide)
		}); err != nil {
		return err
	}
	return register(owned, ResubmitPath, gateway, authorization, app.OwnResubmit,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, req correctionRequest) (any, error) {
			status, replayed, err := service.WriteReview(ctx, p.Scope, actor, p.MembershipID, app.OwnResubmit, id, req.OperationID, app.ReviewInput{
				Decision: review.Resubmit, ExpectedSequence: *req.Revision, Correction: &req.Amounts,
			})
			return result{status, replayed}, mapError(err, app.OwnResubmit)
		})
}

func register[T orgapi.Request](router chi.Router, path string, gateway orgapi.Gateway, authorization access.Authorization, action app.ReviewAction,
	serve func(context.Context, orgapi.Principal, orgapp.CompanyActor, string, T) (any, error)) error {
	policy := app.ReviewPolicy(action)
	records := reviewRecords{action: action, list: path == ListReviewPath || path == OwnListPath}
	authorization.Records = records
	return guarded.Register(router, path, gateway, orgapi.Rule{
		Permission: string(policy.Permission), Write: action.Write(), Fresh: policy.Fresh, RequireRevision: action.Write(), CompanyOnly: true, Success: http.StatusOK,
	}, authorization, policy, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input T) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		return serve(ctx, p, actor, chi.URLParamFromCtx(ctx, "expense_id"), input)
	})
}

func mapError(err error, action app.ReviewAction) error {
	return mapped(err, string(app.ReviewPolicy(action).Permission))
}

func mapped(err error, permission string) error {
	if refused := budgetweb.Refusal(err); refused != nil {
		return refused
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, app.ErrPeriodLocked):
		return orgapi.PeriodLocked
	case errors.Is(err, review.ErrSelfApproval):
		return orgapi.SelfApproval
	case errors.Is(err, review.ErrForbidden), errors.Is(err, permissions.ErrPermissionDenied):
		return orgapi.MissingPermission(permission)
	case errors.Is(err, app.ErrNotFound), errors.Is(err, orgapp.ErrNotFound), errors.Is(err, access.ErrNoMembership):
		return orgapi.NotFound
	case errors.Is(err, access.ErrUnauthenticated), errors.Is(err, orgapp.ErrUnauthenticated):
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
	case errors.Is(err, review.ErrInvalid), errors.Is(err, review.ErrReasonRequired):
		return orgapi.ValidationFailed
	case errors.Is(err, review.ErrConflict), errors.Is(err, review.ErrInvalidTransition):
		return orgapi.Conflict
	case errors.Is(err, audit.ErrReused):
		return orgapi.OperationReused
	default:
		return orgapi.Unavailable
	}
}
