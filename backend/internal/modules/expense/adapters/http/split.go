package http

import (
	"context"
	"net/http"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	ReadSplitPath = prefix + "/{expense_id}/split/read"
	SaveSplitPath = prefix + "/{expense_id}/split/save"
)

// wholeRecords targets the company: a grant over a part of it never divides
// a cost, not even one that it reviews (B-BR-EMP-800).
type wholeRecords struct{ action app.ReviewAction }

func (wholeRecords) Resolve(_ context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}, nil
}

func (r wholeRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || scope != subject.Scope() || facts.Validate(scope) != nil || policy != app.ReviewPolicy(r.action) ||
		facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

// splitRequest names both versions on screen. Version is 0 for an expense that
// was never divided, which the gateway refuses in revision.
type splitRequest struct {
	orgapi.Command
	Version   *int64          `json:"split_version"`
	Dimension string          `json:"dimension"`
	Parts     []app.SplitPart `json:"parts"`
	Reason    string          `json:"reason"`
}

// RegisterSplit mounts the read and the change of how an expense is divided.
func RegisterSplit(router chi.Router, service app.SplitService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if service == nil || authorization.Structure != nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	if err := registerWhole(owned, ReadSplitPath, gateway, authorization, app.ReviewRead,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ readRequest) (any, error) {
			view, err := service.ReadSplit(ctx, p.Scope, actor, p.MembershipID, id)
			return view, mapError(err, app.ReviewRead)
		}); err != nil {
		return err
	}
	return registerWhole(owned, SaveSplitPath, gateway, authorization, app.ReviewDecide,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in splitRequest) (any, error) {
			if in.Version == nil || in.Parts == nil {
				return nil, orgapi.ValidationFailed
			}
			version, replayed, err := service.SaveSplit(ctx, p.Scope, actor, p.MembershipID, id, in.OperationID, app.SplitInput{
				ExpectedSequence: *in.Revision, ExpectedVersion: *in.Version, Dimension: in.Dimension, Parts: in.Parts, Reason: in.Reason,
			})
			return map[string]any{"split_version": version, "replayed": replayed}, mapError(err, app.ReviewDecide)
		})
}

func registerWhole[T orgapi.Request](router chi.Router, path string, gateway orgapi.Gateway, authorization access.Authorization, action app.ReviewAction,
	serve func(context.Context, orgapi.Principal, orgapp.CompanyActor, string, T) (any, error)) error {
	policy, records := app.ReviewPolicy(action), wholeRecords{action}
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
