package adapters

import (
	"context"

	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/jackc/pgx/v5"
)

type FuelingReviewAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
	Structure    *ResourceStructure
}

func (g FuelingReviewAuthority) CheckOwnFuelingTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member string) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil ||
		actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return fuel.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, OwnTarget: true}
	return guard.check(ctx, tx, scope, actor, member, member, fuel.Policy(fuel.ReadAction))
}

func (g FuelingReviewAuthority) CheckFuelingReviewTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, write bool,
) error {
	return g.check(ctx, tx, scope, actor, member, target, fuel.ReviewPolicy(write))
}

// CheckFuelingVoidTx covers the same stored record under the amendment
// permission.
func (g FuelingReviewAuthority) CheckFuelingVoidTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, write bool,
) error {
	return g.check(ctx, tx, scope, actor, member, target, fuel.VoidPolicy(write))
}

func (g FuelingReviewAuthority) check(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, policy access.Policy,
) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil ||
		g.Structure == nil || g.Structure.Kind != FuelingReviewStructure || actor.Validate() != nil ||
		legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return fuel.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, Structure: g.Structure}
	if err := guard.check(ctx, tx, scope, actor, member, target, policy); err != nil {
		return err
	}
	if policy.Effect.Write() {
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
