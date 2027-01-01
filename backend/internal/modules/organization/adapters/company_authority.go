package adapters

import (
	"context"
	"errors"
	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	agreeapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/agreement/application"
	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fueling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	intelapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	checklists "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/application"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/application"
	capabilitypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	connector "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/application"
	data "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/application"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	orgsupport "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/application"
	periods "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"time"
)

// Reuse the same account/proof -> capability -> root -> current authority
// lock order for the concrete legal and structure producers. This accepts only
// source-owned policies, never an arbitrary caller-selected permission.
type companyAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
	// Structure is set only by owners of a structural record kind
	// (EMP-AUTH-006); without it structural grants cover nothing here.
	Structure *ResourceStructure
	// Assignee is set only by the asset owner (EMP-FLEET-006); without it a
	// SELF grant covers no asset here.
	Assignee *ResourceAssignee
	// OwnTarget states that the target is the member's own record (the own
	// assignment list): the target must be the membership itself.
	OwnTarget bool
	// TrackedTrip states that the target is a stored trip whose recorded track
	// is read (EMP-GPS-012): its author is the own record and the trip's
	// driver, and the read is a recorded track.
	TrackedTrip bool
	// LiveTrip states that the target is either the organization live list or
	// a stored trip whose live position is read (EMP-GPS-007).
	LiveTrip bool
	// Reach states that the target is an organization-level list whose owner
	// filters every row (B-BR-EMP-700) and receives the member's reach; nil
	// keeps the list closed to structural grants.
	Reach *permissions.Reach
	// OwnRoles states that the target is the organization and the subject is
	// the member's own roles (EMP-AUTH-007): any live assignment with the
	// permission admits it and the owner proves which one is passed.
	OwnRoles bool
	// Later asks, with Reach, whether the member may give an approval after
	// the first one of a cost (B-BR-EMP-747), or one above a budget line
	// (B-BR-EMP-792).
	Later *laterApproval
}

// laterApproval is one cost and the people behind its approvals so far, or
// with any other part in it.
type laterApproval struct {
	Record  string
	People  []string
	Allowed bool
}

// settle proves the right over the whole company, as the member's own or from
// a delegation of someone with no part in the cost, who did not approve it
// either (B-BR-EMP-725). The audit then names that delegation.
func (l *laterApproval) settle(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, account, member string, assignments []permissions.Assignment, permission permissions.Permission, now time.Time) error {
	own, by, err := permissions.WholeCompany(scope, member, assignments, permission, now)
	if l.Allowed = own; err != nil || own || len(by) == 0 {
		return err
	}
	if err := accesspg.NoteDelegationsTx(ctx, tx, account, by); err != nil {
		return err
	}
	l.Allowed, err = accesspg.SettleDelegationsTx(ctx, tx, scope, l.Record, l.People...)
	return err
}

func (guard companyAuthority) check(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.CompanyActor, member, target string, policy access.Policy, requestedRole ...permissions.Role) error {
	if policy != fiscal.ClientPolicy("list") && policy != fiscal.ClientPolicy("revoke") && policy != fiscal.Policy(false) && policy != fiscal.Policy(true) && policy != orgsupport.Policy(false) && policy != orgsupport.Policy(true) && policy != budget.Policy(false) && policy != budget.Policy(true) && policy != app.LifecyclePolicy(false) && policy != app.LifecyclePolicy(true) && !connector.CompanyPolicy(policy) && policy != fueling.ReviewPolicy(false) && policy != fueling.ReviewPolicy(true) && policy != fueling.HistoryPolicy(false) && policy != fueling.HistoryPolicy(true) && policy != fueling.VoidPolicy(false) && policy != fueling.VoidPolicy(true) &&
		(policy != fueling.Policy(fueling.ReadAction) || !guard.OwnTarget) &&
		policy != fiscal.LookupPolicy() &&
		policy != expense.ReviewPolicy(expense.ReviewRead) && policy != expense.ReviewPolicy(expense.ReviewDecide) &&
		policy != expense.ReviewPolicy(expense.OwnRead) && policy != expense.ReviewPolicy(expense.OwnResubmit) &&
		policy != expense.ReimbursementPolicy(expense.ReimbursementRead) && policy != expense.ReimbursementPolicy(expense.ReimbursementWrite) &&
		policy != fiscal.LedgerReadPolicy() && policy != fiscal.DocumentPolicy(fiscal.ReadDocument) && policy != fiscal.DocumentPolicy(fiscal.PrepareDocument) && policy != fiscal.DocumentPolicy(fiscal.HoldDocument) &&
		policy != data.UsagePolicy() && policy != data.KeyPolicy(data.ListKeys) && policy != data.KeyPolicy(data.IssueKey) &&
		policy != data.KeyPolicy(data.RotateKey) && policy != data.KeyPolicy(data.RevokeKey) && policy != billing.ReadPlanPolicy() && policy != billing.SelectVehiclesPolicy() && policy != exports.Policy(exports.ActionRequest) && policy != exports.Policy(exports.ActionRead) && policy != periods.ApprovalLimitsPolicy(false) && policy != periods.ApprovalLimitsPolicy(true) && policy != periods.PeriodPolicy(periods.PeriodRead) && policy != periods.PeriodPolicy(periods.PeriodClose) && policy != periods.PeriodPolicy(periods.PeriodReopen) && policy != fleet.MeterReviewPolicy(false) && policy != fleet.MeterReviewPolicy(true) && policy != fleet.MeterPolicy(fleet.MeterServiceRecordAction) && policy != tripapp.ReadPolicy() && policy != tripapp.ReviewPolicy(tripapp.ReviewReadAction) && policy != tripapp.ReviewPolicy(tripapp.ReviewDecideAction) && policy != tripapp.ClosePolicy(tripapp.ClosureReadAction) && policy != tripapp.ClosePolicy(tripapp.ClosureWriteAction) && policy != tripapp.HandoverPolicy(tripapp.HandoverReadAction) && policy != tripapp.HandoverPolicy(tripapp.HandoverWriteAction) && policy != tripapp.MissionPolicy(tripapp.MissionRead) && policy != tripapp.MissionPolicy(tripapp.MissionManage) && policy != tripapp.MissionPolicy(tripapp.MissionOwnRead) && policy != fleet.Policy(false) && policy != fleet.Policy(true) && policy != fleet.AssignPolicy() && policy != fleet.SupplierPolicy(false) && policy != fleet.SupplierPolicy(true) && policy != fleet.DriverReservePolicy(false) && policy != fleet.DriverReservePolicy(true) && policy != fleet.ReservePolicy() && policy != checklists.Policy(checklists.TemplateRead) && policy != checklists.Policy(checklists.TemplateManage) && policy != checklists.IncidentPolicy(checklists.IncidentRead) && policy != checklists.IncidentPolicy(checklists.IncidentDecide) && policy != checklists.IncidentPolicy(checklists.IncidentOwn) && policy != app.SettingsMembersPolicy() && policy != members.DevicePolicy(false) && policy != members.DevicePolicy(true) && policy != members.EmployeeMergePolicy(false) && policy != members.EmployeeMergePolicy(true) && policy != members.MembershipAccessPolicy(members.MembershipAccessRead) && policy != members.MembershipAccessPolicy(members.MembershipSuspend) && policy != members.MembershipAccessPolicy(members.MembershipReactivate) && policy != members.InvitationPolicy(members.InvitationIssue) && policy != members.InvitationPolicy(members.InvitationRead) && policy != members.InvitationPolicy(members.InvitationRevoke) && policy != access.RolePolicy(access.RoleAssignAction) && policy != access.RolePolicy(access.RoleEndAction) && policy != access.RolePolicy(access.RoleReadAction) && !access.DelegationManagement(policy) && policy != app.OwnershipTransferProposePolicy() && policy != app.OwnershipTransferReadPolicy() && policy != app.OwnershipTransferAcceptPolicy() && policy != app.OwnershipTransferCancelPolicy() && policy != app.SettingsPolicy(false) && policy != app.SettingsPolicy(true) && policy != app.LegalPolicy(false, false) && policy != app.LegalPolicy(false, true) && policy != app.LegalPolicy(true, true) && policy != app.StructurePolicy(false) && policy != app.StructurePolicy(true) && policy != members.EmployeePolicy(members.EmployeeRead) && policy != members.EmployeePolicy(members.EmployeeReview) && policy != members.EmployeePolicy(members.EmployeeManage) && policy != trackingapp.TrackPolicy() && policy != trackingapp.LivePolicy() && policy != trackingapp.GeofencePolicy(false) && policy != trackingapp.GeofencePolicy(true) && policy != trackingapp.RoutePlanPolicy(false) && policy != trackingapp.RoutePlanPolicy(true) && policy != intelapp.TankPolicy(false) && policy != intelapp.TankPolicy(true) && policy != intelapp.MovementPolicy(false) && policy != intelapp.MovementPolicy(true) && policy != intelapp.PlanPolicy(false) && policy != intelapp.PlanPolicy(true) && policy != intelapp.WorkOrderPolicy(false) && policy != intelapp.WorkOrderPolicy(true) && policy != intelapp.WorkOrderReviewPolicy(false) && policy != intelapp.WorkOrderReviewPolicy(true) && policy != intelapp.MaintenanceRequestPolicy() && policy != intelapp.DriverRequestPolicy() && policy != intelapp.AssetDocumentManagePolicy() && policy != intelapp.KpiPolicy() && policy != intelapp.FindingReadPolicy() && policy != intelapp.FindingResolvePolicy(false) && policy != intelapp.FindingResolvePolicy(true) && policy != intelapp.SettingsManagePolicy() && policy != intelapp.FindingSettingsReadPolicy() && policy != intelapp.AuditReadPolicy() && policy != intelapp.ReportSchedulePolicy(false) && policy != intelapp.ReportSchedulePolicy(true) && policy != intelapp.ReportScheduleStopPolicy() && policy != intelapp.GroupManagePolicy(false) && policy != intelapp.GroupManagePolicy(true) && policy != intelapp.ProtectionPolicy() && policy != agreeapp.AgreementPolicy(false) && policy != agreeapp.AgreementPolicy(true) && policy != agreeapp.AuthorizationPolicy(false) && policy != agreeapp.AuthorizationPolicy(true) {
		return app.ErrUnavailable
	}
	write := policy.Effect == access.ConfigurationWrite || policy.Effect == access.OperationalWrite || policy.Effect == access.RetainedExport
	// Plain reads share the account and root rows, so they run concurrently
	// while writers still wait for them. A settings read can initialize the
	// first version under the root (org_settings_bootstrap locks it FOR
	// UPDATE); two readers holding FOR SHARE would then deadlock on upgrade.
	exclusive := policy.Effect != access.Read || policy == app.SettingsPolicy(false) || policy == app.OwnershipTransferReadPolicy() || policy == members.InvitationPolicy(members.InvitationRead) || policy == access.DelegationPolicy(access.DelegationList)
	queries := q.New(tx)
	var account q.LockLegalAccountRow
	var err error
	if exclusive {
		account, err = queries.LockLegalAccount(ctx, actor.AccountID)
	} else {
		var shared q.ShareLegalAccountRow
		shared, err = queries.ShareLegalAccount(ctx, actor.AccountID)
		account = q.LockLegalAccountRow(shared)
	}
	if err != nil {
		return err
	}
	if account.Status != "active" || account.DeletionPending || (account.ManagedOrg != "" && account.ManagedOrg != scope.OrgID().String()) {
		return app.ErrUnauthenticated
	}
	proof := q.LockLegalProofParams{AccountID: actor.AccountID, SessionID: actor.SessionID, RequireFresh: policy.Fresh}
	if _, err := queries.LockLegalProof(ctx, proof); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrUnauthenticated
		}
		return err
	}
	if write {
		checkCapability := guard.Capabilities.GuardWrite
		if policy.Effect == access.RetainedExport {
			if retained, ok := guard.Capabilities.(interface {
				GuardRetainedExport(context.Context, pgx.Tx, kernel.OrgScope, string) error
			}); ok {
				checkCapability = retained.GuardRetainedExport
			}
		}
		if err := checkCapability(ctx, tx, scope, policy.Capability); err != nil {
			return err
		}
	} else if policy == billing.ReadPlanPolicy() || policy == data.UsagePolicy() {
		// These panels project current subscription facts. Retain the same
		// shared entitlement lock as Data admission, before taking the root.
		if err := capabilitypg.LockEntitlementRead(ctx, tx, scope); err != nil {
			return err
		}
	}
	rootParams := q.LockLegalOrganizationParams{OrgID: scope.OrgID().String(), TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest}
	var root q.LockLegalOrganizationRow
	if exclusive {
		root, err = queries.LockLegalOrganization(ctx, rootParams)
	} else {
		var shared q.ShareLegalOrganizationRow
		shared, err = queries.ShareLegalOrganization(ctx, q.ShareLegalOrganizationParams(rootParams))
		root = q.LockLegalOrganizationRow(shared)
	}
	if err != nil {
		return err
	}
	if !root.HasSnapshot || !root.State.Valid || !root.AcceptedSetup {
		return app.ErrUnavailable
	}
	switch d.State(root.State.String) {
	case d.PendingSetup, d.Active:
	case d.Suspended:
		if write && policy.Effect != access.RetainedExport {
			return access.ErrOrgSuspended
		}
	case d.Archived:
		if write && policy.Effect != access.RetainedExport {
			return access.ErrOrgArchived
		}
	default:
		return app.ErrNotFound
	}
	current, err := guard.Memberships.ActiveByAccountTx(ctx, tx, scope, actor.AccountID)
	if err != nil {
		return access.ErrNoMembership
	}
	membership, err := current.Snapshot(scope)
	if err != nil || membership.ID != member {
		return access.ErrNoMembership
	}
	assignments, err := guard.Roles.CandidatesTx(ctx, tx, scope, member)
	if err != nil {
		return err
	}
	now, err := queries.CurrentOnboardingTime(ctx)
	if err != nil {
		return err
	}
	if !now.Valid || now.InfinityModifier != pgtype.Finite {
		return app.ErrUnavailable
	}
	facts := permissions.ResourceFacts{OrgID: scope.OrgID(), ID: target}
	// Response permission admits a SELF-scoped member to attempt consent.
	// The source store checks the concrete transfer participants under this
	// retained root lock before any read, receipt or state change.
	if policy.Permission == "org.ownership.respond" {
		facts.AssignedTo = member
	}
	// EMP-AGREE-001: this organization authority always proves the fleet
	// party of a station agreement; the station party acts through its own
	// live station grant surface instead (BR-AGREE-001).
	if policy == agreeapp.AgreementPolicy(false) || policy == agreeapp.AgreementPolicy(true) ||
		policy == agreeapp.AuthorizationPolicy(false) || policy == agreeapp.AuthorizationPolicy(true) {
		facts.AgreementSide = permissions.FleetParty
	}
	if len(requestedRole) == 1 {
		facts.RequestedRole = requestedRole[0]
	}
	if guard.Reach != nil {
		// Only Fiscal applies a partial reach to a write (B-BR-FIS-207).
		scopedWrite := policy == fiscal.Policy(true) || policy == fiscal.CashPolicy(true) || policy == fiscal.DocumentPolicy(fiscal.PrepareDocument)
		if target != scope.OrgID().String() || policy.Effect != access.Read && !scopedWrite {
			return app.ErrUnavailable
		}
		*guard.Reach, facts.Collection = permissions.Reach{}, true
	}
	if delegation := access.DelegationManagement(policy); guard.OwnRoles || delegation {
		if !guard.OwnRoles || !delegation || target != scope.OrgID().String() {
			return app.ErrUnavailable
		}
		facts.Collection = true
	}
	// EMP-GPS-012 (EDR-281): the stored trip's author, read under the retained
	// locks, is the own record and the driver of a recorded-track read.
	if guard.TrackedTrip || policy == trackingapp.TrackPolicy() {
		if !guard.TrackedTrip || policy != trackingapp.TrackPolicy() {
			return app.ErrUnavailable
		}
		var author string
		if err := tx.QueryRow(ctx, `SELECT author_membership_id::text FROM org_trips WHERE org_id=$1 AND id=$2`, scope.OrgID().String(), target).Scan(&author); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return app.ErrNotFound
			}
			return err
		}
		facts.AuthoredBy, facts.TripDriver, facts.RecordedTrack = author, author, true
	}
	// EMP-GPS-007: live read of a stored trip carries author/driver without
	// setting RecordedTrack, so a grant of recorded tracks never passes here.
	if guard.LiveTrip || policy == trackingapp.LivePolicy() {
		if !guard.LiveTrip || policy != trackingapp.LivePolicy() {
			return app.ErrUnavailable
		}
		if target != scope.OrgID().String() {
			var author string
			if err := tx.QueryRow(ctx, `SELECT author_membership_id::text FROM org_trips WHERE org_id=$1 AND id=$2`, scope.OrgID().String(), target).Scan(&author); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return app.ErrNotFound
				}
				return err
			}
			facts.AuthoredBy, facts.TripDriver = author, author
		}
	}
	// Under the retained locks and database time, the same structural lookup
	// as Prepare (only for a current structural grant, EDR-161).
	if facts, err = guard.Structure.structureTx(ctx, tx, scope, member, assignments, policy, facts, now.Time); err != nil {
		return err
	}
	// EMP-FLEET-006: the own assignment list is the member's own record; an
	// asset is the member's own record while it is assigned to the member.
	if guard.OwnTarget {
		if target != member {
			return app.ErrUnavailable
		}
		facts.AssignedTo = member
	}
	if facts, err = guard.Assignee.assigneeTx(ctx, tx, scope, member, assignments, policy, facts, now.Time); err != nil {
		return err
	}
	var reach permissions.Reach
	var used []permissions.DelegationOrigin
	if guard.Reach != nil {
		reach, err = permissions.CollectionReach(scope, member, assignments, policy.Permission, facts, now.Time)
	} else if _, err = permissions.CoveringRules(scope, member, assignments, policy.Permission, facts, now.Time); err == nil {
		used, err = permissions.CoveringDelegations(scope, member, assignments, policy.Permission, facts, now.Time)
	}
	if err != nil {
		return err
	}
	// The root/capability locks could have waited: recheck freshness immediately
	// before current reads/mutations, while the original proof rows stay locked.
	if _, err := queries.LockLegalProof(ctx, proof); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrUnauthenticated
		}
		return err
	}
	if guard.Reach != nil {
		*guard.Reach = reach
	}
	if guard.Later != nil {
		return guard.Later.settle(ctx, tx, scope, actor.AccountID, member, assignments, policy.Permission, now.Time)
	}
	if len(used) == 0 {
		return nil
	}
	// EMP-AUTH-007: the action is allowed only by a delegation. The audit names
	// it, and it never decides a record of the person who gave it.
	if err := accesspg.NoteDelegationsTx(ctx, tx, actor.AccountID, used); err != nil {
		return err
	}
	if policy.Effect == access.Read || !permissions.DecidesRecords(policy.Permission) {
		return nil
	}
	free, err := accesspg.SettleDelegationsTx(ctx, tx, scope, target)
	if err != nil {
		return err
	}
	if !free {
		return permissions.DenyPermission(policy.Permission)
	}
	return nil
}

// EmployeeAuthority implements the identity module's explicit transaction port
// without sharing generated SQL or accepting arbitrary permissions.
type EmployeeAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
}

var _ members.EmployeeAuthority = (*EmployeeAuthority)(nil)

func (g *EmployeeAuthority) CheckEmployeeTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor members.EmployeeActor, member, target string, action members.EmployeeAction) error {
	if g == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return members.ErrRegisterUnavailable
	}
	if action != members.EmployeeRead && action != members.EmployeeReview && action != members.EmployeeManage && (action != members.EmployeeLink || target != scope.OrgID().String()) {
		return members.ErrRegisterUnavailable
	}
	err := (companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}).check(ctx, tx, scope, app.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, target, members.EmployeePolicy(action))
	switch {
	case errors.Is(err, capability.ErrEntitlementRequired):
		return access.ErrEntitlementRequired
	case errors.Is(err, app.ErrUnauthenticated):
		return members.ErrEmployeeUnauthenticated
	case errors.Is(err, app.ErrUnavailable):
		return members.ErrRegisterUnavailable
	case errors.Is(err, app.ErrNotFound):
		return members.ErrEmployeeNotFound
	}
	return err
}

// RoleAuthority supplies current company proof through the access module port.
type RoleAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
}

func (g *RoleAuthority) CheckRoleTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor access.CompanyActor, member, target string, action access.RoleAction, requested permissions.Role) ([]permissions.Assignment, error) {
	if g == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil || legalIdentity(scope, target) != nil {
		return nil, access.ErrUnavailable
	}
	policy := access.RolePolicy(action)
	if policy.Validate() != nil {
		return nil, access.ErrUnavailable
	}
	err := (companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}).check(ctx, tx, scope, app.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, target, policy, requested)
	if err != nil {
		switch {
		case errors.Is(err, app.ErrUnauthenticated):
			return nil, access.ErrRoleUnauthenticated
		case errors.Is(err, app.ErrNotFound):
			return nil, access.ErrRoleTargetNotFound
		case errors.Is(err, capability.ErrEntitlementRequired):
			return nil, access.ErrEntitlementRequired
		}
		return nil, err
	}
	return g.Roles.CandidatesTx(ctx, tx, scope, member)
}

// InvitationAuthority retains the normal company proof/root/roles and captures
// actual settings in the same owning transaction. No public redemption occurs.
type InvitationAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
	Settings     app.SettingsIntakeRepository
}

var _ members.InvitationAuthority = (*InvitationAuthority)(nil)

func (g *InvitationAuthority) CheckInvitationTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor members.EmployeeActor, member string, action members.InvitationAction) (members.InvitationAuthorityFacts, error) {
	if g == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || g.Settings == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return members.InvitationAuthorityFacts{}, members.ErrRegisterUnavailable
	}
	policy := members.InvitationPolicy(action)
	if policy.Validate() != nil {
		return members.InvitationAuthorityFacts{}, members.ErrRegisterUnavailable
	}
	e := (companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}).check(ctx, tx, scope, app.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, scope.OrgID().String(), policy)
	if e != nil {
		switch {
		case errors.Is(e, app.ErrUnauthenticated):
			e = members.ErrEmployeeUnauthenticated
		case errors.Is(e, app.ErrNotFound):
			e = members.ErrEmployeeNotFound
		case errors.Is(e, capability.ErrEntitlementRequired):
			e = access.ErrEntitlementRequired
		}
		return members.InvitationAuthorityFacts{}, e
	}
	current, e := g.Memberships.ActiveByAccountTx(ctx, tx, scope, actor.AccountID)
	if e != nil {
		return members.InvitationAuthorityFacts{}, e
	}
	m, e := current.Snapshot(scope)
	if e != nil {
		return members.InvitationAuthorityFacts{}, e
	}
	capture, e := g.Settings.CaptureSettingsTx(ctx, tx, scope)
	if e != nil {
		return members.InvitationAuthorityFacts{}, e
	}
	settings, e := capture.Settings.Snapshot(scope)
	if e != nil {
		return members.InvitationAuthorityFacts{}, e
	}
	candidates, e := g.Roles.CandidatesTx(ctx, tx, scope, member)
	if e != nil {
		return members.InvitationAuthorityFacts{}, e
	}
	return members.InvitationAuthorityFacts{Assignments: candidates, EmployeeID: m.EmployeeID, ValidityDays: settings.Values.Policies.InvitationValidityDays, SettingsRevision: settings.Revision, Now: capture.ReceivedAt}, nil
}

// MembershipAccessAuthority owns the fixed manager policies; it retains actual
// company proof and current authority through the caller's scoped transaction.
type MembershipAccessAuthority struct {
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities setupCapability
}

func (g *MembershipAccessAuthority) CheckMembershipAccessTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor members.EmployeeActor, member string, action members.MembershipAccessAction) (time.Time, error) {
	if g == nil || g.Memberships == nil || g.Roles == nil || g.Capabilities == nil || actor.Validate() != nil || legalIdentity(scope, member) != nil {
		return time.Time{}, members.ErrRegisterUnavailable
	}
	policy := members.MembershipAccessPolicy(action)
	if policy.Validate() != nil {
		return time.Time{}, members.ErrRegisterUnavailable
	}
	e := (companyAuthority{Memberships: g.Memberships, Roles: g.Roles, Capabilities: g.Capabilities}).check(ctx, tx, scope, app.CompanyActor{AccountID: actor.AccountID, SessionID: actor.SessionID}, member, scope.OrgID().String(), policy)
	if e != nil {
		switch {
		case errors.Is(e, app.ErrUnauthenticated):
			e = members.ErrEmployeeUnauthenticated
		case errors.Is(e, app.ErrNotFound):
			e = members.ErrEmployeeNotFound
		case errors.Is(e, app.ErrUnavailable):
			e = members.ErrRegisterUnavailable
		case errors.Is(e, capability.ErrEntitlementRequired):
			e = access.ErrEntitlementRequired
		}
		return time.Time{}, e
	}
	now, e := q.New(tx).CurrentOnboardingTime(ctx)
	if e != nil {
		return time.Time{}, e
	}
	if !now.Valid || now.InfinityModifier != pgtype.Finite {
		return time.Time{}, members.ErrRegisterUnavailable
	}
	return now.Time.UTC(), nil
}

// OffboardingAuthority treats self-leave as an account-bound personal action,
// including suspended/no-role membership. It cannot grant organization access.
type OffboardingAuthority struct{ MembershipAccessAuthority }

func (g *OffboardingAuthority) CheckOffboardingTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor members.EmployeeActor, member string, self, write bool) error {
	if g == nil || scope.Validate() != nil || actor.Validate() != nil {
		return members.ErrEmployeeUnauthenticated
	}
	if !self {
		action := members.MembershipAccessRead
		if write {
			action = members.MembershipSuspend
		}
		_, e := g.CheckMembershipAccessTx(ctx, tx, scope, actor, member, action)
		return e
	}
	queries := q.New(tx)
	account, e := queries.ShareLegalAccount(ctx, actor.AccountID)
	if e != nil {
		return e
	}
	if account.Status != "active" || account.DeletionPending {
		return members.ErrEmployeeUnauthenticated
	}
	if account.ManagedOrg != "" {
		return members.ErrManagedRestricted
	}
	proof := q.LockLegalProofParams{AccountID: actor.AccountID, SessionID: actor.SessionID, RequireFresh: true}
	if _, e = queries.LockLegalProof(ctx, proof); e != nil {
		return members.ErrEmployeeUnauthenticated
	}
	// Prove the selected account binding before exposing any private root facts.
	if g.Memberships == nil {
		return members.ErrRegisterUnavailable
	}
	own, e := g.Memberships.GetTx(ctx, tx, scope, member)
	if errors.Is(e, members.ErrNotFound) {
		return members.ErrEmployeeNotFound
	}
	if e != nil {
		return e
	}
	v, e := own.Snapshot(scope)
	if e != nil {
		return e
	}
	bound, model, e := v.Account.Reference(scope)
	if e != nil || bound != actor.AccountID || model != "EXISTING_ACCOUNT" {
		return members.ErrEmployeeNotFound
	}

	params := q.LockLegalOrganizationParams{OrgID: scope.OrgID().String(), TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest}
	var root q.LockLegalOrganizationRow
	if write {
		root, e = queries.LockLegalOrganization(ctx, params)
	} else {
		v, err := queries.ShareLegalOrganization(ctx, q.ShareLegalOrganizationParams(params))
		root = q.LockLegalOrganizationRow(v)
		e = err
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return members.ErrEmployeeNotFound
	}
	if e != nil {
		return e
	}
	if !root.HasSnapshot || !root.State.Valid || !root.AcceptedSetup {
		return members.ErrRegisterUnavailable
	}
	// A wait on root must not prolong fresh proof.
	if _, e = queries.LockLegalProof(ctx, proof); e != nil {
		return members.ErrEmployeeUnauthenticated
	}
	return nil
}
