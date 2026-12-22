package adapters

import (
	"context"
	"errors"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

var _ review.ApprovalPolicyAuthority = (*PeriodAuthority)(nil)

// CheckApprovalPolicyTx proves the right to the company settings over the
// whole organization, which is where the approval limits hold.
func (g *PeriodAuthority) CheckApprovalPolicyTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor review.PeriodActor, member string, write bool) error {
	if g == nil || meterMissing(tx) || meterMissing(g.Memberships) || meterMissing(g.Roles) || meterMissing(g.Capabilities) || database.ValidateOrgDBTX(ctx, tx, scope) != nil {
		return review.ErrUnavailable
	}
	if actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return review.ErrUnauthenticated
	}
	err := (companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}).check(ctx, tx, scope, org.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, scope.OrgID().String(), review.ApprovalLimitsPolicy(write))
	switch {
	case errors.Is(err, capability.ErrEntitlementRequired):
		return access.ErrEntitlementRequired
	case errors.Is(err, org.ErrUnauthenticated):
		return review.ErrUnauthenticated
	case errors.Is(err, org.ErrNotFound):
		return review.ErrNotFound
	case err != nil || !write:
		return err
	}
	return activeCompany(ctx, tx, scope)
}
