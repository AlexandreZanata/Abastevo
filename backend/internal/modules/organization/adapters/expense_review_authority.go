package adapters

import (
	"context"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/jackc/pgx/v5"
)

type ExpenseReviewAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
	Structure    *ResourceStructure
}

func (g ExpenseReviewAuthority) CheckExpenseReviewTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, action expense.ReviewAction,
) error {
	return g.check(ctx, tx, scope, actor, member, target, action, nil)
}

// ExpenseReviewReachTx proves exp.expense.review over the queue and returns
// which direct costs the reviewer may see (B-BR-EMP-700).
func (g ExpenseReviewAuthority) ExpenseReviewReachTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string,
) (permissions.Reach, error) {
	var reach permissions.Reach
	if err := g.check(ctx, tx, scope, actor, member, scope.OrgID().String(), expense.ReviewRead, &reach); err != nil {
		return permissions.Reach{}, err
	}
	return reach, nil
}

func (g ExpenseReviewAuthority) check(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, action expense.ReviewAction, reach *permissions.Reach,
) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil ||
		g.Structure == nil || g.Structure.Kind != ExpenseReviewStructure || actor.Validate() != nil ||
		legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return expense.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, Structure: g.Structure, OwnTarget: action.Own(), Reach: reach}
	if err := guard.check(ctx, tx, scope, actor, member, target, expense.ReviewPolicy(action)); err != nil {
		return err
	}
	if action.Write() {
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM organizations WHERE org_id=$1`, scope.OrgID().String()).Scan(&state); err != nil {
			return err
		}
		if state != "ACTIVE" {
			return access.ErrSetupIncomplete
		}
	}
	return nil
}
