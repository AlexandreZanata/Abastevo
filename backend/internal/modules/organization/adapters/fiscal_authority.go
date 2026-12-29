package adapters

import (
	"context"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/application"
	"github.com/jackc/pgx/v5"
)

// FiscalAuthority checks organization-wide roles again under the same locks
// that protect role revocations, membership changes and company suspension.
type FiscalAuthority SubscriptionAuthority

func (g FiscalAuthority) CheckFiscalTx(ctx context.Context, tx pgx.Tx, p fiscal.Principal, policy access.Policy) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || p.Actor.Validate() != nil || legalIdentity(p.Scope, p.Member) != nil {
		return fiscal.ErrUnavailable
	}
	if policy != fiscal.Policy(false) && policy != fiscal.Policy(true) && policy != billing.SelectVehiclesPolicy() {
		return fiscal.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if err := guard.check(ctx, tx, p.Scope, p.Actor, p.Member, p.Scope.OrgID().String(), policy); err != nil {
		return err
	}
	if policy.Effect.Write() {
		return activeCompany(ctx, tx, p.Scope)
	}
	return nil
}
