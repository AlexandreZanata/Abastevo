package adapters

import (
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/jackc/pgx/v5"
)

// DelegationAuthority proves the company session and the member's own roles
// for EMP-AUTH-007 and reads the company's limit in the same transaction.
type DelegationAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
	Settings     app.SettingsIntakeRepository
}

var _ access.DelegationAuthority = (*DelegationAuthority)(nil)

func (g *DelegationAuthority) CheckDelegationTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor access.CompanyActor, member string, action access.DelegationAction) (access.DelegationFacts, error) {
	if g == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || g.Settings == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return access.DelegationFacts{}, access.ErrUnavailable
	}
	policy := access.DelegationPolicy(action)
	if policy.Validate() != nil {
		return access.DelegationFacts{}, access.ErrUnavailable
	}
	err := (companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, OwnRoles: true}).check(ctx, tx, scope, app.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, scope.OrgID().String(), policy)
	switch {
	case err == nil:
	case errors.Is(err, app.ErrUnauthenticated):
		return access.DelegationFacts{}, access.ErrRoleUnauthenticated
	case errors.Is(err, app.ErrNotFound):
		return access.DelegationFacts{}, access.ErrNotFound
	case errors.Is(err, capability.ErrEntitlementRequired):
		return access.DelegationFacts{}, access.ErrEntitlementRequired
	default:
		return access.DelegationFacts{}, err
	}
	assignments, err := g.Roles.CandidatesTx(ctx, tx, scope, member)
	if err != nil {
		return access.DelegationFacts{}, err
	}
	facts := access.DelegationFacts{Own: permissions.OwnAssignments(assignments)}
	if action == access.DelegationEnd {
		// Ending needs no limit and works while the company is suspended.
		now, err := q.New(tx).CurrentOnboardingTime(ctx)
		if err != nil {
			return access.DelegationFacts{}, err
		}
		if !now.Valid {
			return access.DelegationFacts{}, access.ErrUnavailable
		}
		facts.Now = now.Time.UTC()
		return facts, nil
	}
	capture, err := g.Settings.CaptureSettingsTx(ctx, tx, scope)
	if err != nil {
		return access.DelegationFacts{}, err
	}
	settings, err := capture.Settings.Snapshot(scope)
	if err != nil {
		return access.DelegationFacts{}, err
	}
	facts.MaximumDays, facts.Now = settings.Values.Policies.DelegationMaximumDays, capture.ReceivedAt
	return facts, nil
}
