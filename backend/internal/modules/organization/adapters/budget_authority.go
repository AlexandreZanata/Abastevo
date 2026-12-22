package adapters

import (
	"context"
	"errors"

	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/jackc/pgx/v5"
)

type BudgetAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
}

func (g BudgetAuthority) CheckBudgetTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string, create bool,
) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil ||
		actor.Validate() != nil ||
		legalIdentity(scope, member) != nil {
		return budget.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if err := guard.check(ctx, tx, scope, actor, member, scope.OrgID().String(), budget.Policy(create)); err != nil {
		return err
	}
	if create {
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

// BudgetExceptionTx answers whether the member may pass a budget line for one
// record (B-BR-EMP-792): the right over the budgets of the whole company, as
// their own or from a delegation of nobody with a part in it. It follows the
// review check, whose locks and noted delegation it keeps.
func (g BudgetAuthority) BudgetExceptionTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, record string, people []string,
) (bool, string, error) {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil ||
		actor.Validate() != nil || legalIdentity(scope, member) != nil || legalIdentity(scope, record) != nil {
		return false, "", budget.ErrUnavailable
	}
	later := laterApproval{Record: record, People: people}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, Reach: &permissions.Reach{}, Later: &later}
	delegation, err := accesspg.AlsoDelegatedTx(ctx, tx, func() error {
		err := guard.check(ctx, tx, scope, actor, member, scope.OrgID().String(), budget.Policy(false))
		if errors.Is(err, permissions.ErrPermissionDenied) {
			return nil
		}
		return err
	})
	if err != nil || !later.Allowed {
		return false, "", err
	}
	return true, delegation, nil
}
