package http

import (
	"context"
	"errors"
	"net/http"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	ApprovalPolicyReadPath = "/v1/orgs/{org_id}/approvals/policy/read"
	ApprovalPolicySavePath = "/v1/orgs/{org_id}/approvals/policy/save"
)

// policyRecords covers the whole organization: the limits have no unit.
type policyRecords struct{}

func (policyRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || subject.Scope() != scope || facts.Validate(scope) != nil || facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || len(rules) == 0 ||
		policy != app.ApprovalLimitsPolicy(false) && policy != app.ApprovalLimitsPolicy(true) {
		return access.ErrUnavailable
	}
	return nil
}

type policyReadRequest struct{ companyRequest }

// policySaveRequest sends both limits: a missing one is refused, and 0 removes
// it, so an old page cannot drop a limit it does not know.
type policySaveRequest struct {
	orgapi.Command
	PolicyRevision *int64 `json:"policy_revision"`
	Second         *int64 `json:"second_from_centavos"`
	Third          *int64 `json:"third_from_centavos"`
}

func mapPolicyError(err error) error {
	switch {
	case errors.Is(err, permissions.ErrPermissionDenied):
		return orgapi.MissingPermission(string(app.ApprovalLimitsPolicy(true).Permission))
	case errors.Is(err, app.ErrPolicyInvalid):
		return orgapi.ValidationFailed
	case errors.Is(err, app.ErrPolicyConflict):
		return orgapi.Conflict
	}
	return periodMapped(err)
}

// RegisterApprovalPolicy mounts the read and the change of the limits.
func RegisterApprovalPolicy(router chi.Router, service app.ApprovalPolicyService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if router == nil || missing(service) || missing(authorization.Source) || missing(authorization.Capabilities) || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	authorization.Records = policyRecords{}
	rule := func(write bool) orgapi.Rule {
		policy := app.ApprovalLimitsPolicy(write)
		return orgapi.Rule{Permission: string(policy.Permission), Write: write, Fresh: policy.Fresh, CompanyOnly: true, Success: http.StatusOK}
	}
	if err := guarded.Register(owned, ApprovalPolicyReadPath, gateway, rule(false), authorization, app.ApprovalLimitsPolicy(false), periodRoot{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, _ policyReadRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		policy, err := service.ReadApprovalPolicy(ctx, p.Scope, actor, p.MembershipID)
		if err != nil {
			return nil, mapPolicyError(err)
		}
		view := map[string]any{"policy_revision": policy.Revision, "default_levels": policy.Default, "second_from_centavos": policy.Second, "third_from_centavos": policy.Third}
		if policy.ChangedAt != nil {
			view["changed_at"] = orgtime.FormatInstant(*policy.ChangedAt)
		}
		return view, nil
	}); err != nil {
		return err
	}
	return guarded.Register(owned, ApprovalPolicySavePath, gateway, rule(true), authorization, app.ApprovalLimitsPolicy(true), periodRoot{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, request policySaveRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		if request.Revision != nil || request.PolicyRevision == nil || request.Second == nil || request.Third == nil {
			return nil, orgapi.ValidationFailed
		}
		revision, replayed, err := service.SaveApprovalPolicy(ctx, p.Scope, actor, p.MembershipID, request.OperationID, *request.PolicyRevision, app.ApprovalLimits{Second: *request.Second, Third: *request.Third})
		if err != nil {
			return nil, mapPolicyError(err)
		}
		return map[string]any{"policy_revision": revision, "replayed": replayed}, nil
	})
}
