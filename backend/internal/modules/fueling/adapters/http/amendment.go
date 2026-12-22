package http

import (
	"context"
	"errors"

	budgetweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	ProposeAmendmentPath  = "/v1/orgs/{org_id}/fuelings/{fueling_id}/amendments/propose"
	DecideAmendmentPath   = "/v1/orgs/{org_id}/fuelings/{fueling_id}/amendments/decide"
	WithdrawAmendmentPath = "/v1/orgs/{org_id}/fuelings/{fueling_id}/amendments/withdraw"
)

// Quantities and amounts travel as text, like the values of the review view.
type proposeAmendmentRequest struct {
	orgapi.Command
	Quantity     string `json:"quantity"`
	PaidCentavos string `json:"paid_centavos"`
	Fill         string `json:"fill"`
	Reason       string `json:"reason"`
}

type decideAmendmentRequest struct {
	orgapi.Command
	AmendmentID  string            `json:"amendment_id"`
	Decision     string            `json:"decision"`
	Reason       string            `json:"reason,omitempty"`
	WarningNotes map[string]string `json:"warning_notes,omitempty"`
	// Exception passes budget lines (B-BR-EMP-791).
	Exception budgetweb.ExceptionRequest `json:"budget_exception"`
}

type withdrawAmendmentRequest struct {
	orgapi.Command
	AmendmentID string `json:"amendment_id"`
}

type amendmentResponse struct {
	app.AmendmentStatus
	Replayed bool `json:"replayed"`
}

func registerAmendments(router chi.Router, service app.AmendmentService, gateway orgapi.Gateway, authorization access.Authorization) error {
	if err := registerReview(router, ProposeAmendmentPath, gateway, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, request proposeAmendmentRequest) (any, error) {
			input, err := app.ParseAmendment(*request.Revision, request.Quantity, request.PaidCentavos, request.Fill, request.Reason)
			if err != nil {
				return nil, mapAmendError(err)
			}
			status, replayed, err := service.ProposeAmendment(ctx, p.Scope, actor, p.MembershipID, id, request.OperationID, input)
			return amendmentResponse{AmendmentStatus: status, Replayed: replayed}, mapAmendError(err)
		}); err != nil {
		return err
	}
	if err := registerReview(router, WithdrawAmendmentPath, gateway, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, request withdrawAmendmentRequest) (any, error) {
			status, replayed, err := service.WithdrawAmendment(ctx, p.Scope, actor, p.MembershipID, id, request.OperationID, request.AmendmentID, *request.Revision)
			return amendmentResponse{AmendmentStatus: status, Replayed: replayed}, mapAmendError(err)
		}); err != nil {
		return err
	}
	return registerReview(router, DecideAmendmentPath, gateway, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, request decideAmendmentRequest) (any, error) {
			status, replayed, err := service.DecideAmendment(ctx, p.Scope, actor, p.MembershipID, id, request.OperationID,
				app.AmendmentDecision{ID: request.AmendmentID, ExpectedSequence: *request.Revision, Decision: request.Decision, Reason: request.Reason, WarningNotes: request.WarningNotes, Exception: request.Exception.Value()})
			return amendmentResponse{AmendmentStatus: status, Replayed: replayed}, mapReviewError(err)
		})
}

// mapAmendError names the right to amend, which these commands need instead of
// the review.
func mapAmendError(err error) error {
	if errors.Is(err, permissions.ErrPermissionDenied) || errors.Is(err, review.ErrForbidden) {
		return orgapi.MissingPermission("fuel.fueling.amend")
	}
	return mapReviewError(err)
}
