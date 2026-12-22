package adapters

import (
	"context"
	"errors"

	heldpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/adapters"
	heldcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/heldcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/jackc/pgx/v5"
)

// HeldCostAuthority proves the fueling or expense review permission over one
// held cost, or over the organization root for a queue (B-BR-EMP-637).
type HeldCostAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
	Structure    *ResourceStructure
}

var _ heldpg.Authority = HeldCostAuthority{}

func (g HeldCostAuthority) CheckHeldCostTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor heldcost.Actor, member, target string, kind heldcost.Kind, write bool) error {
	return g.check(ctx, tx, scope, actor, member, target, kind, write, nil)
}

// HeldCostReachTx proves the kind's review permission over its queue and
// returns which items the reviewer may see (B-BR-EMP-700).
func (g HeldCostAuthority) HeldCostReachTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor heldcost.Actor, member string, kind heldcost.Kind) (permissions.Reach, error) {
	var reach permissions.Reach
	if err := g.check(ctx, tx, scope, actor, member, scope.OrgID().String(), kind, false, &reach); err != nil {
		return permissions.Reach{}, err
	}
	return reach, nil
}

func (g HeldCostAuthority) check(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor heldcost.Actor, member, target string, kind heldcost.Kind, write bool, reach *permissions.Reach) error {
	if meterMissing(tx) || meterMissing(g.Memberships) || meterMissing(g.Roles) || meterMissing(g.Capabilities) || g.Structure == nil || g.Structure.Kind != HeldCostStructure ||
		len(kind.OperationTypes()) == 0 || legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return heldcost.ErrUnavailable
	}
	proof := organization.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}
	if proof.Validate() != nil {
		return heldcost.ErrUnauthorized
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, Structure: g.Structure, Reach: reach}
	if err := guard.check(ctx, tx, scope, proof, member, target, kind.Policy(write)); err != nil {
		switch err := tripReviewAuthorityError(err); {
		case errors.Is(err, tripapp.ErrReviewUnauthorized):
			return heldcost.ErrUnauthorized
		case errors.Is(err, tripapp.ErrUnavailable):
			return heldcost.ErrUnavailable
		case errors.Is(err, tripapp.ErrNotFound):
			return heldcost.ErrNotFound
		default:
			return err
		}
	}
	if write {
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
