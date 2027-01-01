package http

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"

	budgetweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/adapters/http"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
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
	OwnReadPath     = "/v1/orgs/{org_id}/fuelings/{fueling_id}/mine/read"
	ListReviewPath  = "/v1/orgs/{org_id}/fuelings/review/list"
	ReadReviewPath  = "/v1/orgs/{org_id}/fuelings/{fueling_id}/review/read"
	WriteReviewPath = "/v1/orgs/{org_id}/fuelings/{fueling_id}/review/decide"
	KeepBothPath    = "/v1/orgs/{org_id}/fuelings/{fueling_id}/review/keep-both"
	VoidPath        = "/v1/orgs/{org_id}/fuelings/{fueling_id}/void"
)

type ownRequest struct {
	IncludeValues bool `json:"include_values,omitempty"`
}

func (ownRequest) Credentials() orgapi.Session { return orgapi.Session{} }
func (r *ownRequest) UnmarshalJSON(raw []byte) error {
	type plain ownRequest
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return orgapi.Malformed
	}
	return httpapi.DecodeJSON(raw, (*plain)(r))
}

type reviewRequest struct{}

func (reviewRequest) Credentials() orgapi.Session { return orgapi.Session{} }

func (r *reviewRequest) UnmarshalJSON(raw []byte) error {
	type plain reviewRequest
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return orgapi.Malformed
	}
	return httpapi.DecodeJSON(raw, (*plain)(r))
}

type decisionRequest struct {
	orgapi.Command
	Decision        review.Kind       `json:"decision"`
	Reason          string            `json:"reason,omitempty"`
	WarningNotes    map[string]string `json:"warning_notes,omitempty"`
	FuelEnteredTank *bool             `json:"fuel_entered_tank,omitempty"`
	// Exception passes budget lines (B-BR-EMP-791).
	Exception budgetweb.ExceptionRequest `json:"budget_exception"`
}

type keepBothRequest struct {
	orgapi.Command
	OtherID       string `json:"other_fueling_id"`
	OtherRevision int64  `json:"other_revision"`
	Reason        string `json:"reason"`
}

type voidRequest struct {
	orgapi.Command
	Reason          string `json:"reason"`
	FuelEnteredTank *bool  `json:"fuel_entered_tank"`
}

type listRequest struct {
	orgapi.Page
	History bool   `json:"history,omitempty"`
	TripID  string `json:"trip_id,omitempty"`
}

func (listRequest) Credentials() orgapi.Session { return orgapi.Session{} }

type reviewRecords struct {
	policy access.Policy
	queue  bool
}

func (r reviewRecords) target(ctx context.Context, scope kernel.OrgScope) string {
	if r.queue {
		return scope.OrgID().String()
	}
	return chi.URLParamFromCtx(ctx, "fueling_id")
}

func (r reviewRecords) Resolve(ctx context.Context, scope kernel.OrgScope, subject access.Subject) (permissions.ResourceFacts, error) {
	if r.policy == app.Policy(app.ReadAction) {
		return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: subject.MembershipID(), AssignedTo: subject.MembershipID()}, nil
	}
	id := r.target(ctx, scope)
	if !audit.ValidID(id) {
		return permissions.ResourceFacts{}, access.ErrNotFound
	}
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: id, Collection: r.queue}, nil
}

func (r reviewRecords) Check(ctx context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	expected, err := r.Resolve(ctx, scope, subject)
	if err != nil || scope.Validate() != nil || scope != subject.Scope() || policy != r.policy ||
		facts.OrgID != scope.OrgID() || facts.ID != expected.ID || facts.AssignedTo != expected.AssignedTo || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

type response struct {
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
	if err := registerReview(owned, ListReviewPath, gateway, authorization, false,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ string, input listRequest) (any, error) {
			page, err := input.Page.Normalize()
			if err != nil {
				return nil, orgapi.Malformed
			}
			if input.TripID != "" && !audit.ValidID(input.TripID) {
				return nil, orgapi.Malformed
			}
			binding := fmt.Sprintf("fueling.review-queue.v1:%d:%t", page.Limit, input.History)
			if input.TripID != "" {
				binding += ":" + input.TripID
			}
			after, err := gateway.OpenCursor(p, ListReviewPath, binding, page.Cursor)
			if err != nil || after != "" && !audit.ValidID(after) {
				return nil, orgapi.Malformed
			}
			result, err := service.ListReviews(ctx, p.Scope, actor, p.MembershipID, app.ReviewFilter{AfterID: after, Limit: page.Limit, History: input.History, TripID: input.TripID})
			if err != nil {
				return nil, mapReviewError(err)
			}
			var next string
			if result.NextID != "" {
				next, err = gateway.SealCursor(p, ListReviewPath, binding, result.NextID)
				if err != nil {
					return nil, orgapi.Unavailable
				}
			}
			answer := map[string]any{"items": result.Items, "next_cursor": next, "data_mode": "SYNTHETIC"}
			if result.TripPurchases != nil {
				answer["trip_purchases"] = result.TripPurchases
			}
			return answer, nil
		}); err != nil {
		return err
	}
	if err := registerReview(owned, OwnReadPath, gateway, authorization, false,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, input ownRequest) (any, error) {
			view, err := service.ReadOwnReview(ctx, p.Scope, actor, p.MembershipID, id)
			if errors.Is(err, permissions.ErrPermissionDenied) || errors.Is(err, review.ErrForbidden) {
				return nil, orgapi.MissingPermission("fuel.fueling.read")
			}
			if orgapi.InPilot(ctx) {
				view.DataMode = "PILOT"
			}
			if !input.IncludeValues {
				view.Values = nil
			}
			return view, mapReviewError(err)
		}); err != nil {
		return err
	}
	if err := registerReview(owned, ReadReviewPath, gateway, authorization, false,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ reviewRequest) (any, error) {
			view, err := service.ReadReview(ctx, p.Scope, actor, p.MembershipID, id)
			return view, mapReviewError(err)
		}); err != nil {
		return err
	}
	if err := registerReview(owned, KeepBothPath, gateway, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, request keepBothRequest) (any, error) {
			status, replayed, err := service.KeepBoth(ctx, p.Scope, actor, p.MembershipID, id, request.OperationID,
				app.DuplicateInput{ExpectedSequence: *request.Revision, OtherID: request.OtherID, OtherRevision: request.OtherRevision, Reason: request.Reason})
			return response{ReviewStatus: status, Replayed: replayed}, mapReviewError(err)
		}); err != nil {
		return err
	}
	if err := registerReview(owned, VoidPath, gateway, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, request voidRequest) (any, error) {
			if request.FuelEnteredTank == nil {
				return nil, orgapi.ValidationFailed
			}
			status, replayed, err := service.VoidApproved(ctx, p.Scope, actor, p.MembershipID, id, request.OperationID,
				app.VoidInput{ExpectedSequence: *request.Revision, Reason: request.Reason, FuelEnteredTank: *request.FuelEnteredTank})
			return response{ReviewStatus: status, Replayed: replayed}, mapAmendError(err)
		}); err != nil {
		return err
	}
	if err := registerAmendments(owned, service, gateway, authorization); err != nil {
		return err
	}
	return registerReview(owned, WriteReviewPath, gateway, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, request decisionRequest) (any, error) {
			status, replayed, err := service.WriteReview(ctx, p.Scope, actor, p.MembershipID, id, request.OperationID,
				app.ReviewInput{Kind: request.Decision, ExpectedSequence: *request.Revision, Reason: request.Reason,
					WarningNotes: request.WarningNotes, FuelEnteredTank: request.FuelEnteredTank, Exception: request.Exception.Value()})
			return response{ReviewStatus: status, Replayed: replayed}, mapReviewError(err)
		})
}

func registerReview[T orgapi.Request](router chi.Router, path string, gateway orgapi.Gateway, authorization access.Authorization,
	write bool, serve func(context.Context, orgapi.Principal, orgapp.CompanyActor, string, T) (any, error),
) error {
	policy := app.ReviewPolicy(write)
	switch path {
	case OwnReadPath:
		policy = app.Policy(app.ReadAction)
	case VoidPath, ProposeAmendmentPath, WithdrawAmendmentPath:
		policy = app.VoidPolicy(write)
	}
	records := reviewRecords{policy: policy, queue: path == ListReviewPath}
	authorization.Records = records
	return guarded.Register(router, path, gateway, orgapi.Rule{
		Permission: string(policy.Permission), Write: write, Fresh: policy.Fresh, RequireRevision: write, CompanyOnly: true, Success: http.StatusOK,
	}, authorization, policy, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, request T) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		return serve(ctx, p, actor, chi.URLParamFromCtx(ctx, "fueling_id"), request)
	})
}

func mapReviewError(err error) error {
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
		return orgapi.MissingPermission("fuel.fueling.review")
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
	case errors.Is(err, review.ErrInvalid), errors.Is(err, review.ErrReasonRequired), errors.Is(err, app.ErrWarningNotesRequired):
		return orgapi.ValidationFailed
	case errors.Is(err, review.ErrConflict), errors.Is(err, review.ErrInvalidTransition), errors.Is(err, app.ErrDuplicateUnresolved):
		return orgapi.Conflict
	case errors.Is(err, audit.ErrReused):
		return orgapi.OperationReused
	default:
		return orgapi.Unavailable
	}
}
