package http

import (
	"context"
	"errors"
	"net/http"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const PlaceLinkPath = "/v1/orgs/{org_id}/fuelings/{fueling_id}/place/link"

// placeRecords covers the whole organization: a supplier has no unit.
type placeRecords struct{}

func (placeRecords) Resolve(_ context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}, nil
}

func (placeRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || subject.Scope() != scope || facts.Validate(scope) != nil || facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || len(rules) == 0 || policy != app.PlacePolicy(true) {
		return access.ErrUnavailable
	}
	return nil
}

// placeLinkRequest sends the link the person read. An empty supplier removes
// the link, and a missing one is refused.
type placeLinkRequest struct {
	orgapi.Command
	LinkRevision *int64  `json:"link_revision"`
	SupplierID   *string `json:"supplier_id"`
}

func mapPlaceError(err error) error {
	if errors.Is(err, permissions.ErrPermissionDenied) {
		return orgapi.MissingPermission(string(app.PlacePolicy(true).Permission))
	}
	return mapReviewError(err)
}

// RegisterPlace mounts the link of a fueling to a private supplier.
func RegisterPlace(router chi.Router, service app.PlaceService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if router == nil || service == nil || authorization.Source == nil || authorization.Capabilities == nil || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	policy := app.PlacePolicy(true)
	authorization.Records = placeRecords{}
	return guarded.Register(owned, PlaceLinkPath, gateway, orgapi.Rule{Permission: string(policy.Permission), Write: true, Fresh: policy.Fresh, CompanyOnly: true, Success: http.StatusOK},
		authorization, policy, placeRecords{}, func(ctx context.Context, p orgapi.Principal, _ access.Decision, request placeLinkRequest) (any, error) {
			actor, err := organization.CurrentCompanyActor(ctx)
			if err != nil {
				return nil, orgapi.Unauthenticated
			}
			fueling := chi.URLParamFromCtx(ctx, "fueling_id")
			if !audit.ValidID(fueling) {
				return nil, orgapi.NotFound
			}
			if request.Revision != nil || request.LinkRevision == nil || request.SupplierID == nil {
				return nil, orgapi.ValidationFailed
			}
			revision, replayed, err := service.LinkPlace(ctx, p.Scope, actor, p.MembershipID, fueling, request.OperationID, app.PlaceLink{Expected: *request.LinkRevision, SupplierID: *request.SupplierID})
			if err != nil {
				return nil, mapPlaceError(err)
			}
			return map[string]any{"fueling_id": fueling, "link_revision": revision, "replayed": replayed}, nil
		})
}
