//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	roles "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// ownerPeriod adds an organization-wide OWNER period to member. A bounded
// period makes the member a current owner that never counts towards the
// open-ended owner coverage of BR-AUTH-006.
func ownerPeriod(t *testing.T, fx memberAccessFixture, member string, bounded bool) {
	t.Helper()
	to := "NULL"
	if bounded {
		to = "clock_timestamp()+interval '30 days'"
	}
	if e := unitSchemaExec(t, fx.legalFixtureState, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,valid_to,assigned_by,reason)VALUES($1,$2,$3,'OWNER','ORG',$1,clock_timestamp(),`+to+`,$4,'Synthetic owner period')`, fx.scope.OrgID().String(), onboardingID(t), member, fx.member); e != nil {
		t.Fatal(e)
	}
}
func memberActor(fx memberAccessFixture, member string) app.EmployeeActor {
	a := fx.transfer.actors[member]
	return app.EmployeeActor{AccountID: a.AccountID, SessionID: a.SessionID}
}

// protectionDriver adds an active personal-account member holding only a
// SELF-scoped DRIVER role, with its own account.
func protectionDriver(t *testing.T, fx memberAccessFixture) (string, string) {
	t.Helper()
	account := transferPersonalActor(t, fx.transfer).AccountID
	_, member := teamDriver(t, fx.legalFixtureState, account)
	return member, account
}

// BR-AUTH-016: an ADMIN holds idn.membership.manage but never suspends or
// reactivates an owner (production 2026-11-28: ADMIN suspend of an owner
// answered 200). An owner still pauses a co-owner while another owner
// remains, and an ADMIN keeps the ordinary rule for every other member.
func TestMembershipAccessOwnerIsSuspendedOrReactivatedOnlyByAnOwner(t *testing.T) {
	fx := membershipAccessFixture(t)
	coOwner := accessMember(t, fx)
	ownerPeriod(t, fx, coOwner, false)
	admin := accessMember(t, fx)
	driver, _ := protectionDriver(t, fx)
	change := func(a app.EmployeeActor, actorMember, target string, action app.MembershipAccessAction) error {
		t.Helper()
		_, e := fx.access.ChangeMembershipAccess(t.Context(), fx.scope, a, actorMember, app.MembershipAccessWrite{Action: action, MembershipID: target, ExpectedRevision: accessRead(t, fx, target).State.Revision, OperationID: onboardingID(t), Reason: "Synthetic owner protection"})
		return e
	}
	manager := memberActor(fx, admin)
	for _, target := range []string{fx.member, coOwner} {
		if e := change(manager, admin, target, app.MembershipSuspend); !errors.Is(e, d.ErrOwnerProtected) {
			t.Fatal("admin suspended an owner", e)
		}
		if unitState(t, fx, target) != "ACTIVE" {
			t.Fatal("refused owner suspension changed state")
		}
	}
	invitationCount(t, fx.invitationFixtureState, `SELECT count(*) FROM org_membership_access_commands`, 0)
	if e := change(manager, admin, driver, app.MembershipSuspend); e != nil {
		t.Fatal("admin driver suspension", e)
	}
	if e := change(accessActor(fx), fx.member, coOwner, app.MembershipSuspend); e != nil {
		t.Fatal("owner co-owner suspension", e)
	}
	// A suspended owner keeps its live OWNER period: only an owner resumes it.
	if e := change(manager, admin, coOwner, app.MembershipReactivate); !errors.Is(e, d.ErrOwnerProtected) {
		t.Fatal("admin reactivated an owner", e)
	}
	if unitState(t, fx, coOwner) != "SUSPENDED" {
		t.Fatal("refused owner reactivation changed state")
	}
	if e := change(accessActor(fx), fx.member, coOwner, app.MembershipReactivate); e != nil {
		t.Fatal("owner co-owner reactivation", e)
	}
	if e := change(manager, admin, driver, app.MembershipReactivate); e != nil {
		t.Fatal("admin driver reactivation", e)
	}
	invitationCount(t, fx.invitationFixtureState, `SELECT count(*) FROM org_membership_access_commands`, 4)
}

// BR-AUTH-016 for offboarding: an ADMIN may read an owner's review but never
// ends an owner's membership; an owner offboards a co-owner that is not the
// last one, and an ADMIN still offboards a driver.
func TestOffboardingOwnerIsEndedOnlyByAnOwner(t *testing.T) {
	fx := membershipAccessFixture(t)
	s := offboardingStore(t, fx)
	coOwner := accessMember(t, fx)
	ownerPeriod(t, fx, coOwner, false)
	admin := accessMember(t, fx)
	driver, _ := protectionDriver(t, fx)
	complete := func(a app.EmployeeActor, actorMember, target string) error {
		t.Helper()
		v, e := s.ReadOffboarding(t.Context(), fx.scope, a, actorMember, target, false)
		if e != nil {
			t.Fatal("offboarding review", e)
		}
		_, e = s.CompleteOffboarding(t.Context(), fx.scope, a, actorMember, offboardingCommand(t, v))
		return e
	}
	manager := memberActor(fx, admin)
	for _, target := range []string{fx.member, coOwner} {
		if e := complete(manager, admin, target); !errors.Is(e, d.ErrOwnerProtected) {
			t.Fatal("admin offboarded an owner", e)
		}
		if unitState(t, fx, target) != "ACTIVE" {
			t.Fatal("refused owner offboarding changed state")
		}
	}
	invitationCount(t, fx.invitationFixtureState, `SELECT count(*) FROM org_offboarding_commands`, 0)
	if e := complete(manager, admin, driver); e != nil {
		t.Fatal("admin driver offboarding", e)
	}
	if e := complete(accessActor(fx), fx.member, coOwner); e != nil {
		t.Fatal("owner co-owner offboarding", e)
	}
	for target, want := range map[string]string{driver: "ENDED", coOwner: "ENDED", fx.member: "ACTIVE"} {
		if unitState(t, fx, target) != want {
			t.Fatal("offboarding outcome", target, want)
		}
	}
}

func ownerGrantStore(t *testing.T, fx memberAccessFixture) *accesspg.RoleStore {
	t.Helper()
	if _, e := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_role_commands TO "+pgx.Identifier{fx.f.RuntimeRole}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	catalog, e := audit.NewCatalog(accesspg.RoleAuditDefinitions())
	if e != nil {
		t.Fatal(e)
	}
	assignments := accesspg.NewStore(fx.f.Runtime)
	return accesspg.NewRoleStore(fx.f.Runtime, assignments, auditpg.NewStore(fx.f.Runtime, catalog), &orgpg.RoleAuthority{Memberships: fx.store.Memberships, Roles: assignments, Capabilities: fx.flags})
}

// awaitLockWaiters waits until n sessions of this disposable database wait on
// a lock. It watches every login, so script-provisioned roles are seen too.
func awaitLockWaiters(t *testing.T, ctx context.Context, fx memberAccessFixture, n int, done ...chan error) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		for _, c := range done {
			select {
			case e := <-c:
				t.Fatal("command finished before waiting for the target account", e)
			default:
			}
		}
		var waiting int
		if e := fx.f.Admin.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); e != nil {
			t.Fatal("lock observation", e)
		}
		if waiting >= n {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("lock wait not observed", n)
		case <-ticker.C:
		}
	}
}

// BR-AUTH-016 under concurrency: an ADMIN suspension racing an owner's OWNER
// grant to the same member is serialized on the member's account and the
// organization root. Both orders are forced by holding the target account:
// whichever command waits first commits first, and the other one observes it.
// No order leaves an OWNER suspended by a non-owner.
func TestMembershipAccessAdminSuspendRacingOwnerGrantNeverPausesAnOwner(t *testing.T) {
	for _, grantFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "grant_first", false: "suspend_first"}[grantFirst], func(t *testing.T) {
			fx := membershipAccessFixture(t)
			grants := ownerGrantStore(t, fx)
			admin := accessMember(t, fx)
			target, account := protectionDriver(t, fx)
			revision := accessRead(t, fx, target).State.Revision
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			holder, e := fx.f.Admin.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer holder.Rollback(context.Background())
			if _, e := holder.Exec(ctx, `SELECT id FROM accounts WHERE id=$1 FOR UPDATE`, account); e != nil {
				t.Fatal(e)
			}
			suspend := func() error {
				_, e := fx.access.ChangeMembershipAccess(ctx, fx.scope, memberActor(fx, admin), admin, app.MembershipAccessWrite{Action: app.MembershipSuspend, MembershipID: target, ExpectedRevision: revision, OperationID: onboardingID(t), Reason: "Synthetic racing pause"})
				return e
			}
			grant := func() error {
				_, e := grants.AssignRole(ctx, fx.scope, access.CompanyActor{AccountID: fx.actor.AccountID, SessionID: fx.actor.SessionID}, fx.member, onboardingID(t), access.RoleAssignInput{OperationID: onboardingID(t), MembershipID: target, Role: roles.Owner, Scope: roles.OrgScope, TargetID: fx.scope.OrgID().String(), Reason: "Synthetic racing owner grant"})
				return e
			}
			order := []func() error{suspend, grant}
			if grantFirst {
				order = []func() error{grant, suspend}
			}
			results := []chan error{make(chan error, 1), make(chan error, 1)}
			for i, run := range order {
				go func() { results[i] <- run() }()
				awaitLockWaiters(t, ctx, fx, i+1, results[:i+1]...)
			}
			if e := holder.Rollback(ctx); e != nil {
				t.Fatal(e)
			}
			outcome := make([]error, 2)
			for i, c := range results {
				select {
				case outcome[i] = <-c:
				case <-ctx.Done():
					t.Fatal("racing command did not finish", i)
				}
			}
			if outcome[0] != nil {
				t.Fatal("first command", outcome[0])
			}
			if grantFirst && !errors.Is(outcome[1], d.ErrOwnerProtected) {
				t.Fatal("admin suspended a new owner", outcome[1])
			}
			if !grantFirst && !errors.Is(outcome[1], access.ErrRoleTargetNotActive) {
				t.Fatal("owner granted to a suspended member", outcome[1])
			}
			want := map[bool]string{true: "ACTIVE", false: "SUSPENDED"}[grantFirst]
			if unitState(t, fx, target) != want {
				t.Fatal("race outcome state", want)
			}
			invitationCount(t, fx.invitationFixtureState, `SELECT count(*) FROM org_memberships m JOIN org_role_assignments r ON(r.org_id,r.membership_id)=(m.org_id,m.id) WHERE m.org_id=$1 AND m.state='SUSPENDED' AND r.role='OWNER' AND r.ended_at IS NULL`, 0, fx.scope.OrgID().String())
		})
	}
}
