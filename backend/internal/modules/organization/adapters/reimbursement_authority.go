package adapters

import (
	"context"

	"github.com/jackc/pgx/v5"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
)

// ReimbursementAuthority proves the current membership and role under the
// organization lock that also serializes payments (B-BR-EMP-667, 669).
type ReimbursementAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
}

func (g ReimbursementAuthority) CheckReimbursementTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member string, action expense.ReimbursementAction) error {
	policy := expense.ReimbursementPolicy(action)
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || policy.Permission == "" ||
		actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return expense.ErrUnavailable
	}
	target := scope.OrgID().String()
	own := action == expense.ReimbursementOwn || action == expense.ReimbursementPropose
	if own {
		target = member
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, OwnTarget: own}
	if err := guard.check(ctx, tx, scope, actor, member, target, policy); err != nil {
		return err
	}
	if action == expense.ReimbursementWrite || action == expense.ReimbursementPropose {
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
