package adapters

import (
	"context"
	"errors"

	qorg "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	intelapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// ManagementAuthority proves in-transaction company session, capability,
// membership, and role authorization for F6 management, stock, maintenance,
// intelligence, findings, audit, and consolidation endpoints.
type ManagementAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
}

func (g *ManagementAuthority) CheckManagementTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor intelapp.Actor, member string, target string, policy access.Policy, ownTarget bool) error {
	if g == nil || meterMissing(tx) || meterMissing(g.Memberships) || meterMissing(g.Roles) || meterMissing(g.Capabilities) || scope.Validate() != nil {
		return intelapp.ErrUnavailable
	}
	if actor.AccountID == "" || actor.SessionID == "" || legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return intelapp.ErrUnauthenticated
	}
	if policy.Validate() != nil {
		return intelapp.ErrUnavailable
	}
	if err := database.ValidateOrgDBTX(ctx, tx, scope); err != nil {
		return intelapp.ErrUnavailable
	}
	guard := companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities, OwnTarget: ownTarget}
	err := guard.check(ctx, tx, scope, org.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, target, policy)
	switch {
	case err == nil:
	case errors.Is(err, capability.ErrEntitlementRequired):
		return access.ErrEntitlementRequired
	case errors.Is(err, org.ErrUnauthenticated), errors.Is(err, members.ErrEmployeeUnauthenticated):
		return intelapp.ErrUnauthenticated
	case errors.Is(err, org.ErrNotFound), errors.Is(err, members.ErrEmployeeNotFound):
		return intelapp.ErrNotFound
	case errors.Is(err, org.ErrUnavailable), errors.Is(err, members.ErrRegisterUnavailable):
		return intelapp.ErrUnavailable
	default:
		return err
	}
	if policy.Effect == access.Read {
		return nil
	}
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM organizations WHERE org_id=$1`, scope.OrgID().String()).Scan(&state); err != nil {
		return intelapp.ErrUnavailable
	}
	// New work was refused above in a suspended or archived company. A legal
	// hold, a data-subject request or the end of a schedule is not new work.
	if state != "ACTIVE" && (policy.Effect != access.ReduceAccess || state == string(d.PendingSetup)) {
		return access.ErrSetupIncomplete
	}
	return nil
}

// ActivationPermissionsTx runs inside the KPI read transaction, under the
// retained account, proof, membership and organization locks. The resource
// is the whole organization. A structural grant cannot reveal a total.
func (g *ManagementAuthority) ActivationPermissionsTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor intelapp.Actor, member string) (intelapp.ActivationPermissions, error) {
	var allowed intelapp.ActivationPermissions
	if g == nil || meterMissing(g.Roles) || meterMissing(tx) || scope.Validate() != nil || legalIdentity(scope, member) != nil {
		return allowed, intelapp.ErrUnavailable
	}
	if err := database.ValidateOrgDBTX(ctx, tx, scope); err != nil {
		return allowed, intelapp.ErrUnavailable
	}
	roles, err := g.Roles.CandidatesTx(ctx, tx, scope, member)
	if err != nil {
		return allowed, err
	}
	q := qorg.New(tx)
	now, err := q.CurrentOnboardingTime(ctx)
	if err != nil || !now.Valid {
		return allowed, intelapp.ErrUnavailable
	}
	facts := permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	covers := func(permission permissions.Permission) bool {
		_, e := permissions.CoveringRules(scope, member, roles, permission, facts, now.Time)
		return e == nil
	}
	if !covers(intelapp.KpiPolicy().Permission) {
		return allowed, permissions.ErrPermissionDenied
	}
	allowed.Missions = covers("trip.mission.manage")
	allowed.Trips = covers("trip.trip.review")
	allowed.Meters = covers("meter.reading.correct")
	allowed.Fuelings = covers("fuel.fueling.review")
	allowed.Expenses = covers("exp.expense.review")
	allowed.Records = intelapp.ReadableRecords{Trips: covers("trip.trip.read"), Fuelings: covers("fuel.fueling.read"), Expenses: covers("exp.expense.read"),
		WorkOrders: covers("maint.workorder.manage") || covers("maint.workorder.review"),
		Documents:  covers("doc.document.view_content"), Findings: covers(intelapp.FindingReadPolicy().Permission)}
	// Invitation reads additionally require fresh proof. Do not upgrade the
	// shared root lock to re-run the invitation settings bootstrap.
	if covers(members.InvitationPolicy(members.InvitationRead).Permission) {
		proof := qorg.LockLegalProofParams{AccountID: actor.AccountID, SessionID: actor.SessionID, RequireFresh: true}
		if _, err = q.LockLegalProof(ctx, proof); err == nil {
			allowed.Invitations = true
		} else if errors.Is(err, pgx.ErrNoRows) {
			proof.RequireFresh = false
			if _, err = q.LockLegalProof(ctx, proof); err != nil {
				return intelapp.ActivationPermissions{}, intelapp.ErrUnauthenticated
			}
		} else {
			return intelapp.ActivationPermissions{}, err
		}
	}
	return allowed, nil
}
