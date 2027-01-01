package http

import (
	"context"
	"net/http"
	"strconv"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type balances interface {
	ReadBalance(context.Context, kernel.OrgScope, app.Actor, string) (*app.Balance, error)
	Allocate(context.Context, kernel.OrgScope, app.Actor, app.Allocation) (app.Balance, error)
}

type amountRequest struct {
	companyRequest
	SchemaVersion int    `json:"schema_version"`
	OperationID   string `json:"operation_id"`
	Total         string `json:"total_centavos"`
}

func (r amountRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: r.SchemaVersion, OperationID: r.OperationID}
}

type allocationRequest struct {
	companyRequest
	SchemaVersion int         `json:"schema_version"`
	OperationID   string      `json:"operation_id"`
	Revision      *int64      `json:"revision"`
	Total         string      `json:"total_centavos"`
	Amount        string      `json:"line_centavos"`
	Target        *linkTarget `json:"target"`
}

func (r allocationRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: r.SchemaVersion, OperationID: r.OperationID, Revision: r.Revision}
}

func centavos(v string) (int64, bool) {
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil && n >= 0 && strconv.FormatInt(n, 10) == v
}

func registerBalances(owned chi.Router, entry orgapi.Gateway, service app.Service, authorization access.Authorization) error {
	store, ok := service.Repository.(balances)
	if !ok {
		return nil
	}
	resource := documentResource{repository: service.Repository}
	read := app.BalancePolicy()
	if err := guarded.Register(owned, Prefix+"/{document_id}/balance/read", entry, rule(read, http.StatusOK), authorization, read, resource, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input companyRequest) (any, error) {
		id, ok := documentPathID(ctx)
		if !ok {
			return nil, orgapi.NotFound
		}
		balance, err := store.ReadBalance(ctx, p.Scope, principalActor(p), id)
		if err != nil {
			return nil, mapped(err, string(read.Permission))
		}
		if balance == nil {
			return map[string]any{"balance": nil}, nil
		}
		return map[string]any{"balance": balanceJSON(*balance)}, nil
	}); err != nil {
		return err
	}
	confer, allocate := app.ConferPolicy(), app.AllocatePolicy()
	write := func(ctx context.Context, p orgapi.Principal, policy access.Policy, c app.Allocation) (any, error) {
		id, ok := documentPathID(ctx)
		if !ok {
			return nil, orgapi.NotFound
		}
		c.DocumentID = id
		out, err := store.Allocate(ctx, p.Scope, principalActor(p), c)
		if err != nil {
			return nil, mapped(err, string(policy.Permission))
		}
		return balanceJSON(out), nil
	}
	if err := guarded.Register(owned, Prefix+"/{document_id}/amount/record", entry, rule(confer, http.StatusCreated), authorization, confer, resource, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input amountRequest) (any, error) {
		n, ok := centavos(input.Total)
		if !ok {
			return nil, orgapi.ValidationFailed
		}
		return write(ctx, p, confer, app.Allocation{OperationID: input.OperationID, Total: n})
	}); err != nil {
		return err
	}
	gate := rule(allocate, http.StatusCreated)
	gate.RequireRevision = true
	return guarded.Register(owned, Prefix+"/{document_id}/allocations/create", entry, gate, authorization, allocate, resource, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input allocationRequest) (any, error) {
		if input.Target == nil || input.Revision == nil {
			return nil, orgapi.Malformed
		}
		n, ok := centavos(input.Total)
		amount, valid := centavos(input.Amount)
		if !ok || !valid || amount < 1 {
			return nil, orgapi.ValidationFailed
		}
		return write(ctx, p, allocate, app.Allocation{OperationID: input.OperationID, ExpectedRevision: *input.Revision, Total: n, Centavos: amount, Target: input.Target.ref()})
	})
}

func balanceJSON(out app.Balance) map[string]any {
	return map[string]any{"revision": out.Revision, "state": out.State, "total_centavos": strconv.FormatInt(out.Total, 10), "allocated_centavos": strconv.FormatInt(out.Allocated, 10), "remaining_centavos": strconv.FormatInt(out.Remaining, 10), "replayed": out.Replayed}
}
