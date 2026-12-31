package http

import (
	"context"
	"fmt"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	advances           = "/v1/orgs/{org_id}/advances"
	AdvanceListPath    = advances + "/list"
	AdvanceOwnPath     = advances + "/mine/list"
	AdvanceGivePath    = advances + "/give"
	AdvanceReadPath    = advances + "/{advance_id}/read"
	AdvanceSettlePath  = advances + "/{advance_id}/settle"
	AdvanceReturnPath  = advances + "/{advance_id}/return"
	AdvanceReversePath = advances + "/{advance_id}/reverse"
)

// advanceDay is the field that carries the day of each command. A settlement
// happens on the day it is recorded.
var advanceDay = map[app.AdvanceKind]string{app.Given: "given_on", app.Returned: "returned_on"}

type advanceGiveRequest struct {
	orgapi.Command
	EmployeeID string `json:"employee_id"`
	Amount     string `json:"amount_centavos"`
	GivenOn    string `json:"given_on"`
	Method     string `json:"method"`
	Reason     string `json:"reason"`
}

type declineProposal struct {
	orgapi.Command
	ProposalID string `json:"proposal_id"`
}
type advanceOffer struct {
	orgapi.Command
	ExpenseID       string `json:"expense_id"`
	ExpenseRevision int64  `json:"expense_revision"`
	Amount          string `json:"amount_centavos"`
}
type advanceSettleRequest struct {
	ProposalID string `json:"proposal_id,omitempty"`
	orgapi.Command
	ExpenseID       string `json:"expense_id"`
	ExpenseRevision int64  `json:"expense_revision"`
	Amount          string `json:"amount_centavos"`
	Note            string `json:"note,omitempty"`
}

type advanceReturnRequest struct {
	orgapi.Command
	Amount     string `json:"amount_centavos"`
	ReturnedOn string `json:"returned_on"`
	Method     string `json:"method"`
	Note       string `json:"note,omitempty"`
}

// RegisterAdvances serves the advances with the permissions, the lock and the
// error answers of the reimbursements (B-BR-EMP-776..778).
func RegisterAdvances(router chi.Router, service app.AdvanceService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if service == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	for path, action := range map[string]app.ReimbursementAction{AdvanceListPath: app.ReimbursementRead, AdvanceOwnPath: app.ReimbursementOwn} {
		if err := registerReimbursement(owned, path, gateway, authorization, action,
			func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ string, input listRequest) (any, error) {
				page, err := input.Normalize()
				if err != nil || input.State != "" || input.TripID != "" {
					return nil, orgapi.Malformed
				}
				history := string(input.History) == "true"
				binding := fmt.Sprintf("advance.v1:%d:%t", page.Limit, history)
				after, err := gateway.OpenCursor(p, path, binding, page.Cursor)
				if err != nil || after != "" && !audit.ValidID(after) {
					return nil, orgapi.Malformed
				}
				found, err := service.ListAdvances(ctx, p.Scope, actor, p.MembershipID, action, app.ReviewFilter{AfterID: after, Limit: page.Limit, History: history})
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
	if err := registerReimbursement(owned, advances+"/{advance_id}/mine/read", gateway, authorization, app.ReimbursementOwn,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ readRequest) (any, error) {
			view, err := service.ReadOwnAdvance(ctx, p.Scope, actor, p.MembershipID, id)
			return view, reimbursementError(err, app.ReimbursementOwn)
		}); err != nil {
		return err
	}
	if err := registerReimbursement(owned, advances+"/{advance_id}/mine/propose", gateway, authorization, app.ReimbursementPropose,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in advanceOffer) (any, error) {
			replay, err := service.SubmitAdvanceProposal(ctx, p.Scope, actor, p.MembershipID, id, in.OperationID, app.AdvanceInput{Revision: *in.Revision, ExpenseID: in.ExpenseID, ExpenseRevision: in.ExpenseRevision, Amount: in.Amount}, false)
			return map[string]any{"advance_id": id, "proposal_id": in.OperationID, "replayed": replay}, reimbursementError(err, app.ReimbursementPropose)
		}); err != nil {
		return err
	}
	if err := registerReimbursement(owned, advances+"/{advance_id}/decline", gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in declineProposal) (any, error) {
			replay, err := service.SubmitAdvanceProposal(ctx, p.Scope, actor, p.MembershipID, id, in.OperationID, app.AdvanceInput{Revision: *in.Revision, ProposalID: in.ProposalID}, true)
			return map[string]any{"advance_id": id, "proposal_id": in.ProposalID, "replayed": replay}, reimbursementError(err, app.ReimbursementWrite)
		}); err != nil {
		return err
	}
	if err := registerReimbursement(owned, AdvanceReadPath, gateway, authorization, app.ReimbursementRead,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ readRequest) (any, error) {
			view, err := service.ReadAdvance(ctx, p.Scope, actor, p.MembershipID, id)
			return view, reimbursementError(err, app.ReimbursementRead)
		}); err != nil {
		return err
	}
	record := func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, command orgapi.Command, input app.AdvanceInput) (any, error) {
		if input.Kind == app.Given {
			id = command.OperationID
		} else {
			input.Revision = *command.Revision
		}
		revision, replayed, err := service.RecordAdvance(ctx, p.Scope, actor, p.MembershipID, id, command.OperationID, input)
		return map[string]any{"advance_id": id, "entry_id": command.OperationID, "revision": revision, "replayed": replayed}, entryError(err, advanceDay[input.Kind])
	}
	if err := registerReimbursement(owned, AdvanceGivePath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ string, in advanceGiveRequest) (any, error) {
			return record(ctx, p, actor, "", in.Command, app.AdvanceInput{Kind: app.Given, EmployeeID: in.EmployeeID, Amount: in.Amount, Day: in.GivenOn, Method: in.Method, Note: in.Reason})
		}); err != nil {
		return err
	}
	if err := registerReimbursement(owned, AdvanceSettlePath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in advanceSettleRequest) (any, error) {
			return record(ctx, p, actor, id, in.Command, app.AdvanceInput{Kind: app.Settlement, ProposalID: in.ProposalID, ExpenseID: in.ExpenseID, ExpenseRevision: in.ExpenseRevision, Amount: in.Amount, Note: in.Note})
		}); err != nil {
		return err
	}
	if err := registerReimbursement(owned, AdvanceReturnPath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in advanceReturnRequest) (any, error) {
			return record(ctx, p, actor, id, in.Command, app.AdvanceInput{Kind: app.Returned, Amount: in.Amount, Day: in.ReturnedOn, Method: in.Method, Note: in.Note})
		}); err != nil {
		return err
	}
	return registerReimbursement(owned, AdvanceReversePath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in reversalRequest) (any, error) {
			return record(ctx, p, actor, id, in.Command, app.AdvanceInput{Kind: app.AdvanceReversal, ReversedID: in.EntryID, Note: in.Reason})
		})
}
