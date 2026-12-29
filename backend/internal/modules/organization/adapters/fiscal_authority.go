package adapters

import (
	"context"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/application"
	"github.com/jackc/pgx/v5"
)

// FiscalAuthority checks organization-wide roles again under the same locks
// that protect role revocations, membership changes and company suspension.
type FiscalAuthority SubscriptionAuthority

// Both cash permissions require direct grants (B-BR-FIS-011). Filter after
// the normal locked lookup so revocations and scope checks still apply.
type fiscalCashRoles struct{ access.TransactionRepository }

func (r fiscalCashRoles) CandidatesTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member string) ([]permissions.Assignment, error) {
	assignments, err := r.TransactionRepository.CandidatesTx(ctx, tx, scope, member)
	if err != nil {
		return nil, err
	}
	return permissions.OwnAssignments(assignments), nil
}

func (g FiscalAuthority) CheckFiscalTx(ctx context.Context, tx pgx.Tx, p fiscal.Principal, policy access.Policy) error {
	if tx == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || p.Actor.Validate() != nil || legalIdentity(p.Scope, p.Member) != nil {
		return fiscal.ErrUnavailable
	}
	cash := policy == fiscal.CashPolicy(false) || policy == fiscal.CashPolicy(true)
	if !cash && policy != fiscal.Policy(false) && policy != fiscal.Policy(true) && policy != billing.SelectVehiclesPolicy() {
		return fiscal.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if cash {
		guard.Roles = fiscalCashRoles{g.Roles}
	}
	if err := guard.check(ctx, tx, p.Scope, p.Actor, p.Member, p.Scope.OrgID().String(), policy); err != nil {
		return err
	}
	if cash {
		if err := guard.check(ctx, tx, p.Scope, p.Actor, p.Member, p.Scope.OrgID().String(), fiscal.Policy(policy.Effect.Write())); err != nil {
			return err
		}
	}
	if policy.Effect.Write() {
		return activeCompany(ctx, tx, p.Scope)
	}
	return nil
}
