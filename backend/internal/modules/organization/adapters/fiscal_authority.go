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
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// FiscalAuthority checks organization-wide roles again under the same locks
// that protect role revocations, membership changes and company suspension.
type FiscalAuthority SubscriptionAuthority

var _ fiscal.ProviderReader = FiscalAuthority{}

// FiscalProviderTx supplements the ledger read with the legal permission.
// Legal edits and fiscal corrections both take the same root exclusively.
func (g FiscalAuthority) FiscalProviderTx(ctx context.Context, tx pgx.Tx, p fiscal.Principal, establishmentID string) (fiscal.Provider, error) {
	if g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || legalCall(p.Scope, p.Actor, p.Member) != nil {
		return fiscal.Provider{}, fiscal.ErrUnavailable
	}
	if err := database.ValidateOrgTx(ctx, tx, p.Scope); err != nil {
		return fiscal.Provider{}, err
	}
	orgID := p.Scope.OrgID().String()
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}
	if err := guard.check(ctx, tx, p.Scope, p.Actor, p.Member, orgID, org.LegalPolicy(false, false)); err != nil {
		if errors.Is(err, permissions.ErrPermissionDenied) {
			return fiscal.Provider{}, fiscal.ErrLegalDenied
		}
		return fiscal.Provider{}, err
	}
	return fiscalProviderTx(ctx, tx, p, establishmentID)
}

// fiscalProviderTx follows a check of the caller's legal permission.
func fiscalProviderTx(ctx context.Context, tx pgx.Tx, p fiscal.Principal, establishmentID string) (fiscal.Provider, error) {
	orgID := p.Scope.OrgID().String()
	root, err := q.New(tx).ShareLegalOrganization(ctx, q.ShareLegalOrganizationParams{
		OrgID: orgID, TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest,
	})
	if err != nil {
		return fiscal.Provider{}, fiscal.ErrUnavailable
	}
	if root.Pilot || !root.HasSnapshot || !root.AcceptedSetup || !root.State.Valid || d.State(root.State.String) != d.Active {
		return fiscal.Provider{}, fiscal.ErrLegalDenied
	}
	if legalIdentity(p.Scope, establishmentID) != nil {
		return fiscal.Provider{}, fiscal.ErrMissing
	}
	establishment, err := loadEstablishment(ctx, tx, p.Scope, establishmentID)
	if err != nil {
		return fiscal.Provider{}, fiscalProviderError(err)
	}
	site, err := establishment.Snapshot(p.Scope)
	if err != nil {
		return fiscal.Provider{}, fiscal.ErrUnavailable
	}
	// Follow the stored parent, never a caller-selected legal entity.
	entity, err := loadLegal(ctx, tx, p.Scope, site.EntityID)
	if err != nil {
		return fiscal.Provider{}, fiscalProviderError(err)
	}
	parent, err := entity.Snapshot(p.Scope)
	if err != nil {
		return fiscal.Provider{}, fiscal.ErrUnavailable
	}
	if parent.Kind != d.Company || parent.State != d.LegalDeclared || parent.ID != site.EntityID || parent.Identifier != site.CNPJ[:8] {
		return fiscal.Provider{}, fiscal.ErrMissing
	}
	return fiscal.Provider{
		EntityID: parent.ID, EntityRevision: parent.Revision, EstablishmentID: site.ID,
		EstablishmentRevision: site.Revision, CNPJ: site.CNPJ, City: site.MunicipalityCode, Name: parent.LegalName,
	}, nil
}

func fiscalProviderError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fiscal.ErrMissing
	}
	return fiscal.ErrUnavailable
}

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
	if !cash && !owner && policy != fiscal.Policy(false) && policy != fiscal.Policy(true) && policy != fiscal.LookupPolicy() && policy != billing.SelectVehiclesPolicy() {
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
	return g.mandate(ctx, tx, scope, account, member, policy.Effect, "subs.plan.manage", "fiscal.ledger.manage", policy.Permission)
}

// mandate proves without a session that an account still holds direct,
// organization-wide permissions. ReduceAccess finishes work that exists: it
// needs no paid capability and stays open while the company is suspended or
// archived. Any other effect needs both.
func (g FiscalAuthority) mandate(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, account, member string, effect access.Effect, needed ...permissions.Permission) error {
	queries := q.New(tx)
	a, err := queries.ShareLegalAccount(ctx, account)
	if err != nil {
		return fiscalLookup(err)
	}
	if a.Status != "active" || a.DeletionPending || a.ManagedOrg != "" && a.ManagedOrg != scope.OrgID().String() {
		return fiscal.ErrForbidden
	}
	if effect != access.ReduceAccess {
		if err := g.Capabilities.GuardWrite(ctx, tx, scope, "organizations"); err != nil {
			return err
		}
	}
	params := q.LockLegalOrganizationParams{OrgID: scope.OrgID().String(), TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest}
	var root q.LockLegalOrganizationRow
	if effect == access.Read {
		sl, e := queries.ShareLegalOrganization(ctx, q.ShareLegalOrganizationParams(params))
		root, err = q.LockLegalOrganizationRow(sl), e
	} else {
		root, err = queries.LockLegalOrganization(ctx, params)
	}
	if err != nil {
		return fiscalLookup(err)
	}
	state := d.State(root.State.String)
	if !root.HasSnapshot || !root.AcceptedSetup || !root.State.Valid ||
		state != d.Active && (effect != access.ReduceAccess || state != d.Suspended && state != d.Archived) {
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
	for _, permission := range needed {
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
