package adapters

import (
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// FiscalAuthority checks organization-wide roles again under the same locks
// that protect role revocations, membership changes and company suspension.
type FiscalAuthority SubscriptionAuthority

// Both cash permissions require direct grants (B-BR-FIS-011). Filter after
// the normal locked lookup so revocations and scope checks still apply.
type directFiscalRoles struct{ access.TransactionRepository }

func (r directFiscalRoles) CandidatesTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member string) ([]permissions.Assignment, error) {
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
	owner := policy == fiscal.ClientPolicy("list") || policy == fiscal.ClientPolicy("grant") || policy == fiscal.ClientPolicy("revoke")
	if !cash && !owner && policy != fiscal.Policy(false) && policy != fiscal.Policy(true) && policy != billing.SelectVehiclesPolicy() {
		return fiscal.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if cash || owner {
		guard.Roles = directFiscalRoles{g.Roles}
	}
	if err := guard.check(ctx, tx, p.Scope, p.Actor, p.Member, p.Scope.OrgID().String(), policy); err != nil {
		return err
	}
	if cash {
		if err := guard.check(ctx, tx, p.Scope, p.Actor, p.Member, p.Scope.OrgID().String(), fiscal.Policy(policy.Effect.Write())); err != nil {
			return err
		}
	}
	if policy.Effect.Write() && policy.Effect != access.ReduceAccess {
		return activeCompany(ctx, tx, p.Scope)
	}
	return nil
}

// CheckMandateTx is the machine path. It never fabricates a browser session.
// Account, entitlement and root locks precede the stored assignment check.
// The credential owner must still hold the direct, organization-wide rights.
func (g FiscalAuthority) CheckMandateTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, account, member string, policy access.Policy) error {
	if g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || legalIdentity(scope, member) != nil || legalIdentity(scope, account) != nil {
		return fiscal.ErrUnavailable
	}
	if policy != fiscal.Policy(false) && policy != fiscal.Policy(true) && policy != fiscal.CashPolicy(false) && policy != fiscal.CashPolicy(true) {
		return fiscal.ErrForbidden
	}
	if err := database.ValidateOrgTx(ctx, tx, scope); err != nil {
		return err
	}
	queries := q.New(tx)
	a, err := queries.ShareLegalAccount(ctx, account)
	if err != nil {
		return fiscalLookup(err)
	}
	if a.Status != "active" || a.DeletionPending || a.ManagedOrg != "" && a.ManagedOrg != scope.OrgID().String() {
		return fiscal.ErrForbidden
	}
	if err := g.Capabilities.GuardWrite(ctx, tx, scope, "organizations"); err != nil {
		return err
	}
	params := q.LockLegalOrganizationParams{OrgID: scope.OrgID().String(), TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest}
	var root q.LockLegalOrganizationRow
	if policy.Effect.Write() {
		root, err = queries.LockLegalOrganization(ctx, params)
	} else {
		sl, e := queries.ShareLegalOrganization(ctx, q.ShareLegalOrganizationParams(params))
		root, err = q.LockLegalOrganizationRow(sl), e
	}
	if err != nil {
		return fiscalLookup(err)
	}
	if !root.HasSnapshot || !root.AcceptedSetup || !root.State.Valid || root.State.String != "ACTIVE" {
		return fiscal.ErrForbidden
	}
	current, err := g.Memberships.ActiveByAccountTx(ctx, tx, scope, account)
	if err != nil {
		return fiscalLookup(err)
	}
	m, err := current.Snapshot(scope)
	if err != nil || m.ID != member {
		return fiscal.ErrForbidden
	}
	assignments, err := g.Roles.CandidatesTx(ctx, tx, scope, member)
	if err != nil {
		return fiscal.ErrUnavailable
	}
	now, err := queries.CurrentOnboardingTime(ctx)
	if err != nil || !now.Valid {
		return fiscal.ErrUnavailable
	}
	facts := permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	direct := permissions.OwnAssignments(assignments)
	for _, permission := range []permissions.Permission{"subs.plan.manage", "fiscal.ledger.manage", policy.Permission} {
		if _, err := permissions.CoveringRules(scope, member, direct, permission, facts, now.Time); err != nil {
			return fiscal.ErrForbidden
		}
	}
	return nil
}

func fiscalLookup(err error) error {
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, members.ErrNotFound) {
		return fiscal.ErrForbidden
	}
	return fiscal.ErrUnavailable
}
