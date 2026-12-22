package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	histories          = "/v1/orgs/{org_id}/fueling-imports"
	HistoryPreviewPath = histories + "/preview"
	HistoryConfirmPath = histories + "/confirm"
	HistoryListPath    = histories + "/list"
	HistoryReadPath    = histories + "/{import_id}/read"
	HistoryReversePath = histories + "/{import_id}/reverse"
)

// historyRecords covers the whole organization: a sheet names vehicles of any
// unit, so a right over a part of the company is not enough (B-BR-EMP-831).
type historyRecords struct{ policy access.Policy }

func (historyRecords) Resolve(_ context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}, nil
}

func (r historyRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || subject.Scope() != scope || facts.Validate(scope) != nil || facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || len(rules) == 0 || policy != r.policy {
		return access.ErrUnavailable
	}
	return nil
}

type historySheetRequest struct {
	orgapi.Command
	Source       string            `json:"source"`
	Digest       string            `json:"content_sha256"`
	Lines        []app.HistoryLine `json:"lines"`
	PreviewToken string            `json:"preview_token,omitempty"`
}

type historyReverseRequest struct {
	orgapi.Command
	Reason string `json:"reason"`
}

type historyPageRequest struct{ orgapi.Page }

func (historyPageRequest) Credentials() orgapi.Session { return orgapi.Session{} }

func historyError(err error) error {
	if errors.Is(err, permissions.ErrPermissionDenied) {
		return orgapi.MissingPermission(string(app.HistoryPolicy(true).Permission))
	}
	return mapReviewError(err)
}

func registerHistory[T orgapi.Request](router chi.Router, path string, gateway orgapi.Gateway, authorization access.Authorization, write bool,
	serve func(context.Context, orgapi.Principal, orgapp.CompanyActor, T) (any, error),
) error {
	policy := app.HistoryPolicy(write)
	records := historyRecords{policy}
	authorization.Records = records
	return guarded.Register(router, path, gateway, orgapi.Rule{Permission: string(policy.Permission), Write: write, Fresh: policy.Fresh, CompanyOnly: true, Success: http.StatusOK},
		authorization, policy, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, request T) (any, error) {
			actor, err := organization.CurrentCompanyActor(ctx)
			if err != nil {
				return nil, orgapi.Unauthenticated
			}
			return serve(ctx, p, actor, request)
		})
}

// RegisterHistory mounts the import of declared fuelings (EMP-IMPORT-004).
func RegisterHistory(router chi.Router, service app.HistoryService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if router == nil || service == nil || authorization.Source == nil || authorization.Capabilities == nil || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	sheets := gateway
	sheets.Sheets = true
	sheet := func(ctx context.Context, in historySheetRequest) (app.HistorySheet, error) {
		if in.Revision != nil {
			return app.HistorySheet{}, orgapi.Malformed
		}
		return app.HistorySheet{Source: in.Source, Digest: in.Digest, Lines: in.Lines, Pilot: orgapi.InPilot(ctx)}, nil
	}
	if err := registerHistory(owned, HistoryPreviewPath, sheets, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in historySheetRequest) (any, error) {
			input, err := sheet(ctx, in)
			if err != nil || in.PreviewToken != "" {
				return nil, orgapi.Malformed
			}
			preview, err := service.PreviewHistory(ctx, p.Scope, actor, p.MembershipID, input)
			if err != nil {
				return nil, historyError(err)
			}
			token, err := gateway.SealCursor(p, HistoryConfirmPath, input.PayloadDigest(), preview.Proof)
			if err != nil {
				return nil, orgapi.Unavailable
			}
			return map[string]any{"preview": preview, "preview_token": token, "data_mode": "SYNTHETIC"}, nil
		}); err != nil {
		return err
	}
	if err := registerHistory(owned, HistoryConfirmPath, sheets, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in historySheetRequest) (any, error) {
			input, err := sheet(ctx, in)
			if err != nil || in.PreviewToken == "" {
				return nil, orgapi.Malformed
			}
			// An expired or foreign token proves no preview. The service still
			// answers a batch that is already stored, and refuses a new one.
			proof, _ := gateway.OpenCursor(p, HistoryConfirmPath, input.PayloadDigest(), in.PreviewToken)
			batch, replayed, err := service.ConfirmHistory(ctx, p.Scope, actor, p.MembershipID, in.OperationID, proof, input)
			if err != nil {
				return nil, historyError(err)
			}
			return map[string]any{"import": batch, "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
		}); err != nil {
		return err
	}
	if err := registerHistory(owned, HistoryReversePath, gateway, authorization, true,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in historyReverseRequest) (any, error) {
			if in.Revision != nil {
				return nil, orgapi.Malformed
			}
			batch, replayed, err := service.UndoHistory(ctx, p.Scope, actor, p.MembershipID, chi.URLParamFromCtx(ctx, "import_id"), in.OperationID, in.Reason)
			if err != nil {
				return nil, historyError(err)
			}
			return map[string]any{"import": batch, "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
		}); err != nil {
		return err
	}
	if err := registerHistory(owned, HistoryListPath, gateway, authorization, false,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in historyPageRequest) (any, error) {
			page, err := in.Normalize()
			if err != nil {
				return nil, orgapi.Malformed
			}
			binding := fmt.Sprintf("fueling.import.v1:%d", page.Limit)
			after, err := gateway.OpenCursor(p, HistoryListPath, binding, page.Cursor)
			if err != nil || after != "" && !audit.ValidID(after) {
				return nil, orgapi.Malformed
			}
			found, err := service.ListHistory(ctx, p.Scope, actor, p.MembershipID, after, page.Limit)
			if err != nil {
				return nil, historyError(err)
			}
			next := ""
			if found.NextID != "" {
				if next, err = gateway.SealCursor(p, HistoryListPath, binding, found.NextID); err != nil {
					return nil, orgapi.Unavailable
				}
			}
			return map[string]any{"items": found.Items, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
		}); err != nil {
		return err
	}
	return registerHistory(owned, HistoryReadPath, gateway, authorization, false,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, in historyPageRequest) (any, error) {
			page, err := in.Normalize()
			if err != nil {
				return nil, orgapi.Malformed
			}
			id := chi.URLParamFromCtx(ctx, "import_id")
			binding, line := fmt.Sprintf("fueling.import.lines.v1:%s:%d", id, page.Limit), 0
			after, err := gateway.OpenCursor(p, HistoryReadPath, binding, page.Cursor)
			if err == nil && after != "" {
				line, err = strconv.Atoi(after)
			}
			if err != nil {
				return nil, orgapi.Malformed
			}
			view, err := service.ReadHistory(ctx, p.Scope, actor, p.MembershipID, id, line, page.Limit)
			if err != nil {
				return nil, historyError(err)
			}
			next := ""
			if view.NextLine != 0 {
				if next, err = gateway.SealCursor(p, HistoryReadPath, binding, strconv.Itoa(view.NextLine)); err != nil {
					return nil, orgapi.Unavailable
				}
			}
			return map[string]any{"import": view.Batch, "lines": view.Rows, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
		})
}
