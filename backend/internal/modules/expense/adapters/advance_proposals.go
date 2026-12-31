package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/expense"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/jackc/pgx/v5"
	"strconv"
)

func ownAdvance(ctx context.Context, queries *q.Queries, org, member, account, employee string) error {
	own, err := queries.OwnAdvanceEmployee(ctx, q.OwnAdvanceEmployeeParams{OrgID: org, MemberID: member, AccountID: account, EmployeeID: employee})
	if err != nil {
		return err
	}
	if !own {
		return app.ErrNotFound
	}
	return nil
}
func decideProposal(ctx context.Context, queries *q.Queries, org, member, id, operation string, in app.AdvanceInput, amount int64, accept bool) error {
	n, err := queries.DecideAdvanceProposal(ctx, q.DecideAdvanceProposalParams{OrgID: org, Operation: operation, MemberID: member, ProposalID: in.ProposalID,
		AdvanceID: id, AdvanceRevision: in.Revision, ExpenseID: in.ExpenseID, ExpenseRevision: in.ExpenseRevision, AmountCentavos: amount, Accept: accept})
	if err != nil {
		return err
	}
	if n != 1 {
		return review.ErrConflict
	}
	return nil
}

// Approval is part of RecordAdvance's existing payment transaction. A suggestion
// and a decline record no movement and therefore never alter a balance.
func (s ReimbursementStore) SubmitAdvanceProposal(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, in app.AdvanceInput, decline bool) (bool, error) {
	if !audit.ValidID(id) || !audit.ValidID(operation) || in.Revision <= 0 || decline && !audit.ValidID(in.ProposalID) || !decline && (!audit.ValidID(in.ExpenseID) || in.ExpenseRevision <= 0) {
		return false, review.ErrInvalid
	}
	action, kind := app.ReimbursementPropose, advanceTarget+".proposed"
	if decline {
		action, kind = app.ReimbursementWrite, advanceTarget+".declined"
	}
	org := scope.OrgID().String()
	payload, err := json.Marshal([]any{1, org, id, member, kind, in})
	if err != nil {
		return false, app.ErrUnavailable
	}
	hash := sha256.Sum256(payload)
	record := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: kind, TargetType: advanceTarget, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
	replayed := false
	err = s.transaction(ctx, scope, actor, member, action, func(tx pgx.Tx, queries *q.Queries) error {
		held, err := queries.ReadAdvance(ctx, q.ReadAdvanceParams{OrgID: org, AdvanceID: id})
		if err != nil {
			if err == pgx.ErrNoRows {
				return app.ErrNotFound
			}
			return err
		}
		if decline {
			person, err := queries.AdvanceEmployee(ctx, q.AdvanceEmployeeParams{OrgID: org, AccountID: actor.AccountID, EmployeeID: held.EmployeeID})
			if err != nil {
				return err
			}
			if person.Own {
				return review.ErrSelfApproval
			}
			if err := delegatedByOthers(ctx, tx, scope, id, held.EmployeeID); err != nil {
				return err
			}
		} else if err := ownAdvance(ctx, queries, org, member, actor.AccountID, held.EmployeeID); err != nil {
			return err
		}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, record, func(ctx context.Context, tx pgx.Tx) error {
			if held.Revision != in.Revision {
				return review.ErrConflict
			}
			if decline {
				return decideProposal(ctx, queries, org, member, id, operation, in, 0, false)
			}
			amount, err := strconv.ParseInt(in.Amount, 10, 64)
			if err != nil || amount < 1 || amount > held.OpenCentavos || strconv.FormatInt(amount, 10) != in.Amount {
				return review.ErrInvalid
			}
			cost, _, err := readReimbursement(ctx, queries, org, actor.AccountID, in.ExpenseID)
			if err != nil {
				return err
			}
			if !cost.Own || cost.EmployeeID != held.EmployeeID {
				return app.ErrNotFound
			}
			if cost.Revision != in.ExpenseRevision || amount > cost.DueCentavos-cost.PaidCentavos {
				return review.ErrConflict
			}
			pending, err := queries.PendingAdvanceExpense(ctx, q.PendingAdvanceExpenseParams{OrgID: org, ExpenseID: in.ExpenseID, ExpenseRevision: in.ExpenseRevision})
			if err != nil {
				return err
			}
			if pending {
				return review.ErrConflict
			}
			return queries.InsertAdvanceProposal(ctx, q.InsertAdvanceProposalParams{OrgID: org, ID: operation, AdvanceID: id, ExpenseID: in.ExpenseID, AmountCentavos: amount, AdvanceRevision: in.Revision, ExpenseRevision: in.ExpenseRevision, Proposer: member})
		})
		return err
	})
	return replayed, err
}
