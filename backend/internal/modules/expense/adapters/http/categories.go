package http

import (
	"context"
	"errors"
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
	ListCategoriesPath = "/v1/orgs/{org_id}/expense-categories/list"
	SaveCategoryPath   = "/v1/orgs/{org_id}/expense-categories/save"
	ReadCategoryPath   = prefix + "/{expense_id}/category/read"
	SetCategoryPath    = prefix + "/{expense_id}/category/set"
)

// categoryRecords covers the whole company: its categories have no unit.
type categoryRecords struct{ write bool }

func (categoryRecords) Resolve(_ context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}, nil
}

func (r categoryRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || scope != subject.Scope() || facts.Validate(scope) != nil || policy != app.CategoriesPolicy(r.write) ||
		facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

// saveCategoryRequest names the version on screen, which a new category does
// not have.
type saveCategoryRequest struct {
	orgapi.Command
	Action   string `json:"action"`
	ID       string `json:"category_id,omitempty"`
	Version  int64  `json:"category_version,omitempty"`
	Category string `json:"category,omitempty"`
	Name     string `json:"name,omitempty"`
}

type setCategoryRequest struct {
	orgapi.Command
	Choice     *int64 `json:"choice_revision"`
	CategoryID string `json:"category_id"`
	Version    int64  `json:"category_version,omitempty"`
}

func mapCategory(err error) error {
	switch {
	case errors.Is(err, app.ErrCategoryName):
		return orgapi.UnitDuplicate("name")
	case errors.Is(err, access.ErrLimitReached):
		return orgapi.LimitReached
	}
	return mapped(err, string(app.CategoriesPolicy(true).Permission))
}

// RegisterCategories mounts the categories of the company. whole has no
// structure, because they belong to the company; reviews reaches the records of
// each reviewer.
func RegisterCategories(router chi.Router, service app.CategoryService, cookies company.Handler, gateway orgapi.Gateway, whole, reviews access.Authorization) error {
	if service == nil || whole.Structure != nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	if err := registerCategories(owned, ListCategoriesPath, gateway, whole, false,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ readRequest) (any, error) {
			items, err := service.ListCategories(ctx, p.Scope, actor, p.MembershipID)
			return map[string]any{"items": items, "limit": app.MaxCategories}, mapCategory(err)
		}); err != nil {
		return err
	}
	if err := registerCategories(owned, SaveCategoryPath, gateway, whole, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in saveCategoryRequest) (any, error) {
			if in.Revision != nil {
				return nil, orgapi.ValidationFailed
			}
			id, version, replayed, err := service.SaveCategory(ctx, p.Scope, actor, p.MembershipID, in.OperationID, app.CategoryInput{Command: in.Action, ID: in.ID, ExpectedVersion: in.Version, Category: in.Category, Name: in.Name})
			return map[string]any{"category_id": id, "category_version": version, "replayed": replayed}, mapCategory(err)
		}); err != nil {
		return err
	}
	if err := register(owned, ReadCategoryPath, gateway, reviews, app.ReviewRead,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ readRequest) (any, error) {
			view, err := service.ReadCategory(ctx, p.Scope, actor, p.MembershipID, id)
			return view, mapError(err, app.ReviewRead)
		}); err != nil {
		return err
	}
	return register(owned, SetCategoryPath, gateway, reviews, app.ReviewDecide,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in setCategoryRequest) (any, error) {
			if in.Choice == nil {
				return nil, orgapi.ValidationFailed
			}
			revision, replayed, err := service.ChooseCategory(ctx, p.Scope, actor, p.MembershipID, id, in.OperationID, app.ChoiceInput{
				ExpectedSequence: *in.Revision, ExpectedRevision: *in.Choice, CategoryID: in.CategoryID, CategoryVersion: in.Version,
			})
			return map[string]any{"choice_revision": revision, "replayed": replayed}, mapError(err, app.ReviewDecide)
		})
}

func registerCategories[T orgapi.Request](router chi.Router, path string, gateway orgapi.Gateway, authorization access.Authorization, write bool,
	serve func(context.Context, orgapi.Principal, orgapp.CompanyActor, T) (any, error)) error {
	policy, records := app.CategoriesPolicy(write), categoryRecords{write}
	authorization.Records = records
	return guarded.Register(router, path, gateway, orgapi.Rule{
		Permission: string(policy.Permission), Write: write, Fresh: policy.Fresh, CompanyOnly: true, Success: http.StatusOK,
	}, authorization, policy, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input T) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		return serve(ctx, p, actor, input)
	})
}
