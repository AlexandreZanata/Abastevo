package adapters

import (
	"context"
	"errors"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// CheckReturnsTx uses the review module's company proof, with the current
// membership as the only possible target.
func (g *PeriodAuthority) CheckReturnsTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor review.PeriodActor, member, record string) error {
	policy := review.ReturnPolicy(record)
	if g == nil || meterMissing(tx) || meterMissing(g.Memberships) || meterMissing(g.Roles) || meterMissing(g.Capabilities) ||
		policy.Validate() != nil || database.ValidateOrgDBTX(ctx, tx, scope) != nil {
		return review.ErrUnavailable
	}
	if actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return review.ErrUnauthenticated
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, OwnTarget: true}
	err := guard.check(ctx, tx, scope, org.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, member, policy)
	switch {
	case errors.Is(err, org.ErrUnauthenticated):
		return review.ErrUnauthenticated
	case errors.Is(err, org.ErrNotFound):
		return review.ErrNotFound
	}
	return err
}
