package adapters

import (
	"context"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/jackc/pgx/v5"
)

// SupplierAuthority covers the organization's own registry (EMP-FLEET-009).
// A supplier has no unit, so only an organization-wide role reaches it.
type SupplierAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
}

func (g SupplierAuthority) CheckSupplierTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor fleet.FleetActor, member string, policy access.Policy) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil ||
		policy != fleet.SupplierPolicy(false) && policy != fleet.SupplierPolicy(true) && policy != fleet.Policy(false) {
		return fleet.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	company := organization.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}
	if err := guard.check(ctx, tx, scope, company, member, scope.OrgID().String(), policy); err != nil {
		return fleetDenial(err)
	}
	if policy.Effect == access.Read {
		return nil
	}
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM organizations WHERE org_id=$1`, scope.OrgID().String()).Scan(&state); err != nil {
		return err
	}
	if state != "ACTIVE" {
		return access.ErrSetupIncomplete
	}
	return nil
}
