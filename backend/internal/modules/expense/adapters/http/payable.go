package http

import (
	"context"
	"encoding/json"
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
	payables            = "/v1/orgs/{org_id}/payables"
	PayableListPath     = payables + "/list"
	PayableExpensesPath = payables + "/expenses/list"
	PayableCreatePath   = payables + "/create"
	PayableReadPath     = payables + "/{payable_id}/read"
	PayablePayPath      = payables + "/{payable_id}/pay"
	PayableReversePath  = payables + "/{payable_id}/reverse"
	PayableCancelPath   = payables + "/{payable_id}/cancel"
)

// payableListRequest serves both lists: history belongs to the payables and
// on_account to the expenses without one.
type payableListRequest struct {
	orgapi.Page
	History    json.RawMessage `json:"history,omitempty"`
	OnAccount  json.RawMessage `json:"on_account,omitempty"`
	SupplierID string          `json:"supplier_id,omitempty"`
}

func (payableListRequest) Credentials() orgapi.Session { return orgapi.Session{} }
func (r *payableListRequest) UnmarshalJSON(raw []byte) error {
	type plain payableListRequest
	if err := readObject(raw, (*plain)(r)); err != nil {
		return err
	}
	for _, flag := range []json.RawMessage{r.History, r.OnAccount} {
		switch string(flag) {
		case "", "false", "true":
		default:
			return orgapi.Malformed
		}
	}
	return nil
}

type payableCreateRequest struct {
	orgapi.Command
	SupplierID string   `json:"supplier_id"`
	Document   string   `json:"document_number,omitempty"`
	DueOn      string   `json:"due_on,omitempty"`
	ExpenseIDs []string `json:"expense_ids"`
	Amount     string   `json:"amount_centavos"`
}

type payableCancelRequest struct {
	orgapi.Command
	Reason string `json:"reason"`
}

// RegisterPayables serves what the company owes its suppliers with the
// permission, the lock and the error answers of the reimbursements
// (B-BR-EMP-828..829).
func RegisterPayables(router chi.Router, service app.PayableService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if service == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	for _, path := range []string{PayableListPath, PayableExpensesPath} {
		if err := registerReimbursement(owned, path, gateway, authorization, app.ReimbursementRead,
			func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ string, input payableListRequest) (any, error) {
				page, err := input.Normalize()
				if err != nil || input.SupplierID != "" && !audit.ValidID(input.SupplierID) || path == PayableListPath && input.OnAccount != nil || path == PayableExpensesPath && input.History != nil {
					return nil, orgapi.Malformed
				}
				filter := app.PayableFilter{Limit: page.Limit, SupplierID: input.SupplierID, History: string(input.History) == "true", OnAccount: string(input.OnAccount) == "true"}
				binding := fmt.Sprintf("payable.v1:%d:%t:%t:%s", filter.Limit, filter.History, filter.OnAccount, filter.SupplierID)
				filter.AfterID, err = gateway.OpenCursor(p, path, binding, page.Cursor)
				if err != nil || filter.AfterID != "" && !audit.ValidID(filter.AfterID) {
					return nil, orgapi.Malformed
				}
				answer, next, err := payablePage(ctx, service, p, actor, path, filter)
				if err != nil {
					return nil, reimbursementError(err, app.ReimbursementRead)
				}
				if next != "" {
					if next, err = gateway.SealCursor(p, path, binding, next); err != nil {
						return nil, orgapi.Unavailable
					}
				}
				answer["next_cursor"], answer["data_mode"] = next, "SYNTHETIC"
				return answer, nil
			}); err != nil {
			return err
		}
	}
	if err := registerReimbursement(owned, PayableReadPath, gateway, authorization, app.ReimbursementRead,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, _ readRequest) (any, error) {
			view, err := service.ReadPayable(ctx, p.Scope, actor, p.MembershipID, id)
			return view, reimbursementError(err, app.ReimbursementRead)
		}); err != nil {
		return err
	}
	record := func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, command orgapi.Command, input app.PayableInput) (any, error) {
		if input.Kind == app.PayableRecorded {
			id = command.OperationID
		} else {
			input.Revision = *command.Revision
		}
		revision, replayed, err := service.RecordPayable(ctx, p.Scope, actor, p.MembershipID, id, command.OperationID, input)
		return map[string]any{"payable_id": id, "entry_id": command.OperationID, "revision": revision, "replayed": replayed}, reimbursementError(err, app.ReimbursementWrite)
	}
	if err := registerReimbursement(owned, PayableCreatePath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, _ string, in payableCreateRequest) (any, error) {
			return record(ctx, p, actor, "", in.Command, app.PayableInput{Kind: app.PayableRecorded, SupplierID: in.SupplierID, Document: in.Document, DueOn: in.DueOn, ExpenseIDs: in.ExpenseIDs, Amount: in.Amount})
		}); err != nil {
		return err
	}
	if err := registerReimbursement(owned, PayablePayPath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in paymentRequest) (any, error) {
			return record(ctx, p, actor, id, in.Command, app.PayableInput{Kind: app.PayablePayment, Amount: in.Amount, PaidOn: in.PaidOn, Method: in.Method, Note: in.Note})
		}); err != nil {
		return err
	}
	if err := registerReimbursement(owned, PayableReversePath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in reversalRequest) (any, error) {
			return record(ctx, p, actor, id, in.Command, app.PayableInput{Kind: app.PayableReversal, ReversedID: in.EntryID, Note: in.Reason})
		}); err != nil {
		return err
	}
	return registerReimbursement(owned, PayableCancelPath, gateway, authorization, app.ReimbursementWrite,
		func(ctx context.Context, p orgapi.Principal, actor orgapp.CompanyActor, id string, in payableCancelRequest) (any, error) {
			return record(ctx, p, actor, id, in.Command, app.PayableInput{Kind: app.PayableCancellation, Note: in.Reason})
		})
}

// payablePage reads one page of either list and the identifier that the next
// page starts after.
func payablePage(ctx context.Context, service app.PayableService, p orgapi.Principal, actor orgapp.CompanyActor, path string, filter app.PayableFilter) (map[string]any, string, error) {
	if path == PayableExpensesPath {
		page, err := service.ListPayableExpenses(ctx, p.Scope, actor, p.MembershipID, filter)
		return map[string]any{"items": page.Items}, page.NextID, err
	}
	page, err := service.ListPayables(ctx, p.Scope, actor, p.MembershipID, filter)
	return map[string]any{"items": page.Items, "open_records": page.OpenRecords, "open_centavos": page.OpenCentavos,
		"overdue_records": page.OverdueRecords, "overdue_centavos": page.OverdueCentavos}, page.NextID, err
}
