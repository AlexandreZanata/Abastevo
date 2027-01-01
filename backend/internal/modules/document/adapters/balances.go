package adapters

import (
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/document"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

const balanceAction = "document.balance.recorded"

// A fueling link is evidence of its single projected expense. The owner
// of that projection supplies its identity, never the client.
type FuelingExpense interface {
	FuelingExpenseTx(context.Context, pgx.Tx, kernel.OrgScope, string) (string, error)
}

func (s *Store) Allocate(ctx context.Context, scope kernel.OrgScope, actor app.Actor, c app.Allocation) (app.Balance, error) {
	if err := s.ready(scope, actor, c.DocumentID); err != nil {
		return app.Balance{}, err
	}
	if err := c.Validate(scope); err != nil {
		return app.Balance{}, err
	}
	var out app.Balance
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		var err error
		out, err = s.allocate(ctx, tx, scope, actor, c)
		return err
	})
	if err != nil {
		return app.Balance{}, storeError(ctx, err)
	}
	return out, nil
}

func (s *Store) allocate(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, c app.Allocation) (app.Balance, error) {
	org := scope.OrgID().String()
	queries := q.New(tx)
	row, err := queries.DocumentForUpdate(ctx, q.DocumentForUpdateParams{OrgID: org, ID: c.DocumentID})
	if err != nil {
		return app.Balance{}, err
	}
	policy := app.AllocatePolicy()
	if c.ExpectedRevision == 0 {
		policy = app.ConferPolicy()
	}
	if err := s.Authority.CheckDocumentTx(ctx, tx, scope, actor, policy, app.Facts{TargetID: row.ID, AuthoredBy: row.CreatedBy}); err != nil {
		return app.Balance{}, err
	}
	if row.StorageState != "STORED" {
		return app.Balance{}, app.ErrConflict
	}
	expenseID := ""
	if c.ExpectedRevision > 0 {
		resolver, err := s.Targets.Resolver(c.Target.Kind)
		if err != nil {
			return app.Balance{}, err
		}
		read := access.Policy{Permission: "exp.expense.read", Capability: "organizations", Effect: access.Read}
		if c.Target.Kind == domain.Fueling {
			read.Permission = "fuel.fueling.read"
		}
		if _, err := s.target(ctx, tx, scope, actor, read, resolver, c.Target); err != nil {
			return app.Balance{}, err
		}
		_, err = queries.DocumentLinkByTarget(ctx, q.DocumentLinkByTargetParams{OrgID: org, DocumentID: c.DocumentID, TargetKind: string(c.Target.Kind), TargetID: c.Target.ID})
		if err != nil {
			return app.Balance{}, err
		}
		expenseID = c.Target.ID
		if c.Target.Kind == domain.Fueling {
			costs, ok := s.Targets[domain.Expense].(FuelingExpense)
			if !ok {
				return app.Balance{}, app.ErrUnavailable
			}
			expenseID, err = costs.FuelingExpenseTx(ctx, tx, scope, c.Target.ID)
			if err != nil {
				return app.Balance{}, err
			}
		}
	}
	history, err := queries.DocumentBalanceHistory(ctx, q.DocumentBalanceHistoryParams{OrgID: org, DocumentID: c.DocumentID})
	if err != nil {
		return app.Balance{}, err
	}
	digest := c.Digest(scope, actor)
	for _, h := range history {
		if h.OperationID == c.OperationID {
			if h.RequestHash != digest {
				return app.Balance{}, app.ErrOperationReused
			}
			return app.Balance{Revision: h.Revision, Total: h.TotalCentavos, Allocated: h.AllocatedCentavos, Remaining: h.TotalCentavos - h.AllocatedCentavos, State: h.ReconciliationState, Replayed: true}, nil
		}
	}
	if c.ExpectedRevision != int64(len(history)) || len(history) > 0 && history[0].TotalCentavos != c.Total {
		return app.Balance{}, app.ErrConflict
	}
	document, err := domain.New(scope, row.ID, row.OriginalSha256)
	if err != nil {
		return app.Balance{}, app.ErrUnavailable
	}
	document, err = document.WithAmount(c.Total)
	if err != nil {
		return app.Balance{}, app.ErrInvalid
	}
	lines := make([]domain.AllocationLine, 0, len(history))
	add := func(id string, amount int64) error {
		target, err := domain.NewTarget(scope, domain.Expense, id)
		if err != nil {
			return app.ErrUnavailable
		}
		document, err = document.Link(target)
		if err != nil {
			return app.ErrConflict
		}
		lines = append(lines, domain.AllocationLine{Target: target, Centavos: amount})
		return nil
	}
	for _, h := range history {
		if h.Revision > 1 {
			if err := add(h.ExpenseID, h.LineCentavos); err != nil {
				return app.Balance{}, err
			}
		}
	}
	if expenseID != "" {
		if err := add(expenseID, c.Centavos); err != nil {
			return app.Balance{}, err
		}
		document, err = document.Allocate(lines)
		if err != nil {
			if errors.Is(err, domain.ErrExceedsAmount) {
				return app.Balance{}, app.ErrConflict
			}
			return app.Balance{}, app.ErrInvalid
		}
	}
	out := app.Balance{Revision: c.ExpectedRevision + 1, Total: c.Total, Allocated: document.Allocated(), Remaining: c.Total - document.Allocated(), State: string(document.Statuses().Reconciliation)}
	event := audit.Event{OperationID: c.OperationID, ActorID: actor.AccountID, Action: balanceAction, TargetType: targetType, TargetID: c.DocumentID, RequestHash: digest}
	replayed, err := s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
		return q.New(tx).InsertDocumentBalance(ctx, q.InsertDocumentBalanceParams{OrgID: org, DocumentID: c.DocumentID, Revision: out.Revision, OperationID: c.OperationID, CreatedBy: actor.MembershipID, RequestHash: digest, TotalCentavos: c.Total, AllocatedCentavos: out.Allocated, LineCentavos: c.Centavos, TargetKind: string(c.Target.Kind), TargetID: c.Target.ID, ExpenseID: expenseID, ReconciliationState: out.State})
	})
	if err != nil {
		return app.Balance{}, err
	}
	if replayed {
		return app.Balance{}, app.ErrUnavailable
	}
	return out, nil
}

// ReadBalance returns no document content or link identifiers. A nil
// balance is an unknown total and must not be displayed as zero.
func (s *Store) ReadBalance(ctx context.Context, scope kernel.OrgScope, actor app.Actor, id string) (*app.Balance, error) {
	if err := s.ready(scope, actor, id); err != nil {
		return nil, err
	}
	var balance *app.Balance
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		qx := q.New(tx)
		org := scope.OrgID().String()
		row, err := qx.DocumentForShare(ctx, q.DocumentForShareParams{OrgID: org, ID: id})
		if err != nil {
			return err
		}
		if err := s.Authority.CheckDocumentTx(ctx, tx, scope, actor, app.BalancePolicy(), app.Facts{TargetID: id, AuthoredBy: row.CreatedBy}); err != nil {
			return err
		}
		if row.StorageState != "STORED" {
			return app.ErrConflict
		}
		rows, err := qx.DocumentBalanceHistory(ctx, q.DocumentBalanceHistoryParams{OrgID: org, DocumentID: id})
		if err != nil || len(rows) == 0 {
			return err
		}
		h := rows[len(rows)-1]
		balance = &app.Balance{Revision: h.Revision, Total: h.TotalCentavos, Allocated: h.AllocatedCentavos, Remaining: h.TotalCentavos - h.AllocatedCentavos, State: h.ReconciliationState}
		return nil
	})
	if err != nil {
		return nil, storeError(ctx, err)
	}
	return balance, nil
}
