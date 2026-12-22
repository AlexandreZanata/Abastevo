package adapters

import (
	"context"

	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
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
	return g.check(ctx, tx, scope, actor, member, target, fuel.ReviewPolicy(write), nil, nil)
}

// FuelingReviewReachTx proves fuel.fueling.review over the queue and returns
// which fuelings the reviewer may see (B-BR-EMP-700).
func (g FuelingReviewAuthority) FuelingReviewReachTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string,
) (permissions.Reach, error) {
	var reach permissions.Reach
	if err := g.check(ctx, tx, scope, actor, member, scope.OrgID().String(), fuel.ReviewPolicy(false), &reach, nil); err != nil {
		return permissions.Reach{}, err
	}
	return reach, nil
}

// LaterFuelingApprovalTx answers whether the member may approve a fueling
// that these people already approved (B-BR-EMP-747).
func (g FuelingReviewAuthority) LaterFuelingApprovalTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, fueling string, people []string,
) (bool, error) {
	later := laterApproval{Record: fueling, People: people}
	err := g.check(ctx, tx, scope, actor, member, scope.OrgID().String(), fuel.ReviewPolicy(false), &permissions.Reach{}, &later)
	return later.Allowed, err
}

// CheckFuelingVoidTx covers the same stored record under the amendment
// permission.
func (g FuelingReviewAuthority) CheckFuelingVoidTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, write bool,
) error {
	return g.check(ctx, tx, scope, actor, member, target, fuel.VoidPolicy(write), nil, nil)
}

// CheckFuelingPlaceTx proves the right to maintain the suppliers over the whole
// organization, which is what linking a fueling to one needs (EDR-430).
func (g FuelingReviewAuthority) CheckFuelingPlaceTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string, write bool,
) error {
	return g.checkCompany(ctx, tx, scope, actor, member, fuel.PlacePolicy(write))
}

// CheckFuelingHistoryTx proves the right to import over the whole organization
// (B-BR-EMP-831).
func (g FuelingReviewAuthority) CheckFuelingHistoryTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string, write bool,
) error {
	return g.checkCompany(ctx, tx, scope, actor, member, fuel.HistoryPolicy(write))
}

// checkCompany proves a right that no unit, asset or team can narrow.
func (g FuelingReviewAuthority) checkCompany(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member string, policy access.Policy,
) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return fuel.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if err := guard.check(ctx, tx, scope, actor, member, scope.OrgID().String(), policy); err != nil || !policy.Effect.Write() {
		return err
	}
	return activeCompany(ctx, tx, scope)
}

// activeCompany refuses a change while the setup is not finished.
func activeCompany(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) error {
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM organizations WHERE org_id=$1`, scope.OrgID().String()).Scan(&state); err != nil {
		return err
	}
	if state != "ACTIVE" {
		return access.ErrSetupIncomplete
	}
	return nil
}

func (g FuelingReviewAuthority) check(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope,
	actor organization.CompanyActor, member, target string, policy access.Policy, reach *permissions.Reach, later *laterApproval,
) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil ||
		g.Structure == nil || g.Structure.Kind != FuelingReviewStructure || actor.Validate() != nil ||
		legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return fuel.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, Structure: g.Structure, Reach: reach, Later: later}
	if err := guard.check(ctx, tx, scope, actor, member, target, policy); err != nil {
		return err
	}
	if policy.Effect.Write() {
		return activeCompany(ctx, tx, scope)
	}
	return nil
}
