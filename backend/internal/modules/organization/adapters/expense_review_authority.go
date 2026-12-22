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
	return g.check(ctx, tx, scope, actor, member, target, action, nil, nil)
}

// ExpenseReviewReachTx proves exp.expense.review over the queue and returns
// which direct costs the reviewer may see (B-BR-EMP-700).
func (g ExpenseReviewAuthority) ExpenseReviewReachTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string,
) (permissions.Reach, error) {
	var reach permissions.Reach
	if err := g.check(ctx, tx, scope, actor, member, scope.OrgID().String(), expense.ReviewRead, &reach, nil); err != nil {
		return permissions.Reach{}, err
	}
	return reach, nil
}

// LaterExpenseApprovalTx answers whether the member may approve an expense
// that these people already approved (B-BR-EMP-747).
func (g ExpenseReviewAuthority) LaterExpenseApprovalTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, id string, people []string,
) (bool, error) {
	later := laterApproval{Record: id, People: people}
	err := g.check(ctx, tx, scope, actor, member, scope.OrgID().String(), expense.ReviewRead, &permissions.Reach{}, &later)
	return later.Allowed, err
}

// CheckWholeExpenseReviewTx proves the review over the whole company. A grant of
// one unit, team or vehicle is not enough, even over this expense
// (B-BR-EMP-800, 808).
func (g ExpenseReviewAuthority) CheckWholeExpenseReviewTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string, action expense.ReviewAction,
) error {
	if action.Own() {
		return expense.ErrUnavailable
	}
	return g.check(ctx, tx, scope, actor, member, scope.OrgID().String(), action, nil, nil)
}

// CheckExpenseCategoriesTx proves the right to the company settings, which is
// where the categories of expenses are (B-BR-EMP-810).
func (g ExpenseReviewAuthority) CheckExpenseCategoriesTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string, write bool,
) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return expense.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if err := guard.check(ctx, tx, scope, actor, member, scope.OrgID().String(), expense.CategoriesPolicy(write)); err != nil || !write {
		return err
	}
	return activeCompany(ctx, tx, scope)
}

func (g ExpenseReviewAuthority) check(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, action expense.ReviewAction, reach *permissions.Reach, later *laterApproval,
) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil ||
		g.Structure == nil || g.Structure.Kind != ExpenseReviewStructure || actor.Validate() != nil ||
		legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return expense.ErrUnavailable
	}
	// Over the whole company there is no record to place in a unit or a team.
	structure := g.Structure
	if reach == nil && target == scope.OrgID().String() {
		structure = nil
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, Structure: structure, OwnTarget: action.Own(), Reach: reach, Later: later}
	if err := guard.check(ctx, tx, scope, actor, member, target, expense.ReviewPolicy(action)); err != nil {
		return err
	}
	if action.Write() {
		return activeCompany(ctx, tx, scope)
	}
	return nil
}
