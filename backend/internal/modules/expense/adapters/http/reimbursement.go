package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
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
	reimbursements           = "/v1/orgs/{org_id}/reimbursements"
	ReimbursementListPath    = reimbursements + "/list"
	ReimbursementOwnPath     = reimbursements + "/mine/list"
	ReimbursementReadPath    = reimbursements + "/{expense_id}/read"
	ReimbursementPayPath     = reimbursements + "/{expense_id}/pay"
	ReimbursementReversePath = reimbursements + "/{expense_id}/reverse"
)

// reimbursementRecords targets the whole company for finance work and the
// member itself for the own list.
type reimbursementRecords struct{ action app.ReimbursementAction }

func (r reimbursementRecords) Resolve(_ context.Context, scope kernel.OrgScope, subject access.Subject) (permissions.ResourceFacts, error) {
	facts := permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	if r.action == app.ReimbursementOwn || r.action == app.ReimbursementPropose {
		facts.ID, facts.AssignedTo = subject.MembershipID(), subject.MembershipID()
	}
	return facts, nil
}

func (r reimbursementRecords) Check(ctx context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	expected, err := r.Resolve(ctx, scope, subject)
	if err != nil || scope.Validate() != nil || scope != subject.Scope() || facts.Validate(scope) != nil || policy != app.ReimbursementPolicy(r.action) ||
		facts.OrgID != scope.OrgID() || facts.ID != expected.ID || facts.AssignedTo != expected.AssignedTo || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

type paymentRequest struct {
	orgapi.Command
	Amount string `json:"amount_centavos"`
	PaidOn string `json:"paid_on"`
	Method string `json:"method"`
	Note   string `json:"note,omitempty"`
}

type reversalRequest struct {
	orgapi.Command
	EntryID string `json:"entry_id"`
	Reason  string `json:"reason"`
}

func RegisterReimbursements(router chi.Router, service app.ReimbursementService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if service == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	for path, action := range map[string]app.ReimbursementAction{ReimbursementListPath: app.ReimbursementRead, ReimbursementOwnPath: app.ReimbursementOwn} {
		if err := registerReimbursement(owned, path, gateway, authorization, action,
			func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ string, input listRequest) (any, error) {
				page, err := input.Normalize()
				if err != nil {
					return nil, orgapi.Malformed
				}
				history := string(input.History) == "true"
				binding := fmt.Sprintf("reimbursement.v1:%d:%t", page.Limit, history)
				after, err := gateway.OpenCursor(p, path, binding, page.Cursor)
				if err != nil || after != "" && !audit.ValidID(after) {
					return nil, orgapi.Malformed
				}
				found, err := service.ListReimbursements(ctx, p.Scope, actor, p.MembershipID, action, app.ReviewFilter{AfterID: after, Limit: page.Limit, History: history})
				if err != nil {
					return nil, reimbursementError(err, action)
				}
				next := ""
				if found.NextID != "" {
					if next, err = gateway.SealCursor(p, path, binding, found.NextID); err != nil {
						return nil, orgapi.Unavailable
					}
				}
				return map[string]any{"items": found.Items, "open_records": found.OpenRecords, "open_centavos": found.OpenCentavos, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
			}); err != nil {
			return err
		}
	}
	if err := registerReimbursement(owned, ReimbursementReadPath, gateway, authorization, app.ReimbursementRead,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ readRequest) (any, error) {
			view, err := service.ReadReimbursement(ctx, p.Scope, actor, p.MembershipID, id)
			return view, reimbursementError(err, app.ReimbursementRead)
		}); err != nil {
		return err
	}
	record := func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id, operation string, input app.PaymentInput) (any, error) {
		revision, replayed, err := service.RecordReimbursement(ctx, p.Scope, actor, p.MembershipID, id, operation, input)
		return map[string]any{"entry_id": operation, "revision": revision, "replayed": replayed}, entryError(err, "paid_on")
	}
	if err := registerReimbursement(owned, ReimbursementPayPath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in paymentRequest) (any, error) {
			return record(ctx, p, actor, id, in.OperationID, app.PaymentInput{Revision: *in.Revision, Amount: in.Amount, PaidOn: in.PaidOn, Method: in.Method, Note: in.Note})
		}); err != nil {
		return err
	}
	return registerReimbursement(owned, ReimbursementReversePath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in reversalRequest) (any, error) {
			if !audit.ValidID(in.EntryID) {
				return nil, orgapi.ValidationFailed
			}
			return record(ctx, p, actor, id, in.OperationID, app.PaymentInput{Revision: *in.Revision, ReversedID: in.EntryID, Note: in.Reason})
		})
}

// registerReimbursement serves one route. The served identifier is the cost, the
// advance or the payable that the path names, empty for a list and for a new
// record, which has no revision to name.
func registerReimbursement[T orgapi.Request](router chi.Router, path string, gateway orgapi.Gateway, authorization access.Authorization, action app.ReimbursementAction,
	serve func(context.Context, orgapi.Principal, orgapp.CompanyActor, string, T) (any, error)) error {
	policy, records, write := app.ReimbursementPolicy(action), reimbursementRecords{action}, action == app.ReimbursementWrite || action == app.ReimbursementPropose
	authorization.Records = records
	return guarded.Register(router, path, gateway, orgapi.Rule{
		Permission: string(policy.Permission), Write: write, Fresh: policy.Fresh, RequireRevision: write && path != AdvanceGivePath && path != PayableCreatePath, CompanyOnly: true, Success: http.StatusOK,
	}, authorization, policy, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input T) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		return serve(ctx, p, actor, chi.URLParamFromCtx(ctx, "expense_id")+chi.URLParamFromCtx(ctx, "advance_id")+chi.URLParamFromCtx(ctx, "payable_id"), input)
	})
}

func reimbursementError(err error, action app.ReimbursementAction) error {
	return mapped(err, string(app.ReimbursementPolicy(action).Permission))
}

// entryError names the field of a refused day (B-BR-EMP-846). A command without
// a day of its own names none.
func entryError(err error, day string) error {
	if day != "" {
		switch {
		case errors.Is(err, app.ErrDayAfterToday):
			return orgapi.EntryDayValidation(day, "AFTER_TODAY")
		case errors.Is(err, app.ErrDayTooEarly):
			return orgapi.EntryDayValidation(day, "TOO_EARLY")
		}
	}
	return reimbursementError(err, app.ReimbursementWrite)
}
