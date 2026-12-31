package domain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models of this file are in contracts/lean/Abastevo/Rules/Emp0Membership.lean.

func leanID(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }

func leanEmp0Scope(t *testing.T, n int) kernel.OrgScope {
	t.Helper()
	id, err := kernel.ParseOrgID(leanID(n))
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

func leanEmp0Refusal(t *testing.T, err error) string {
	t.Helper()
	for _, known := range []struct {
		err  error
		name string
	}{{d.ErrScope, "scope"}, {d.ErrConflict, "conflict"}, {d.ErrRevision, "revision"}, {d.ErrTransition, "transition"},
		{d.ErrConditions, "conditions"}, {d.ErrEnded, "ended"}, {d.ErrMerged, "merged"}, {d.ErrRevoked,
			"revoked"}, {d.ErrInvalid, "invalid"},
		{d.ErrSelfSuspension, "self"}, {d.ErrMergeConflict, "merge-conflict"}, {d.ErrOpenResponsibilities, "open"}} {
		if errors.Is(err, known.err) {
			return known.name
		}
	}
	t.Fatalf("a refusal without a name: %v", err)
	return ""
}

func leanEmployee(t *testing.T, scope kernel.OrgScope, id int, state string, revision int64, merged bool) d.Employee {
	t.Helper()
	held := d.EmployeeSnapshot{OrgID: scope.OrgID(), ID: leanID(id), State: d.EmployeeState(state), Revision: revision}
	if merged {
		held.MergedInto = leanID(99)
	}
	employee, err := d.RehydrateEmployee(scope, held)
	if err != nil {
		t.Fatal(err)
	}
	return employee
}

type leanWorker struct {
	Refusal, State string
	Merged         bool
	Revision       int64
}

func leanWorkerOf(t *testing.T, scope kernel.OrgScope, id int, next d.Employee, err error) leanWorker {
	t.Helper()
	if err != nil {
		return leanWorker{Refusal: leanEmp0Refusal(t, err)}
	}
	v, err := next.Snapshot(scope)
	if err != nil || v.ID != leanID(id) {
		t.Fatalf("the person changed: %v", err)
	}
	if _, err := d.RehydrateEmployee(scope, v); err != nil {
		t.Errorf("the change left a person that cannot be stored: %v", err)
	}
	return leanWorker{State: string(v.State), Merged: v.MergedInto != "", Revision: v.Revision}
}

func TestLeanEmp0Employee(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type in struct {
		State, To                       string
		Merged, Owner, Reviewed, Reason bool
		Revision, Expected              int64
	}
	leancontract.Replay(t, "emp0/employee", func(c in) leanWorker {
		next, err := leanEmployee(t, scope, 5, c.State, c.Revision, c.Merged).Transition(scope, c.Expected,
			d.EmployeeState(c.To),
			d.EmployeeConditions{OwnershipProtected: c.Owner, ResponsibilitiesReviewed: c.Reviewed, ReasonRecorded: c.Reason})
		return leanWorkerOf(t, scope, 5, next, err)
	})
}

func leanReason(given bool) string {
	if given {
		return "Retorno ao quadro"
	}
	return " "
}

func TestLeanEmp0Rehire(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type in struct {
		State                    string
		Merged, Reason           bool
		Revision, Expected, Live int64
	}
	leancontract.Replay(t, "emp0/rehire", func(c in) leanWorker {
		next, err := d.PlanRehire(scope, leanEmployee(t, scope, 5, c.State, c.Revision, c.Merged), c.Expected, c.Live,
			leanReason(c.Reason))
		return leanWorkerOf(t, scope, 5, next, err)
	})
}

func TestLeanEmp0Join(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type in struct {
		Source, Survivor                           string
		Same, SourceMerged, SurvivorMerged, Reason bool
		SourceRevision, SurvivorRevision           int64
		ExpectedSource, ExpectedSurvivor           int64
		SourceLive, SurvivorLive, Teams            int64
	}
	leancontract.Replay(t, "emp0/join", func(c in) leanWorker {
		survivor := 6
		if c.Same {
			survivor = 5
		}
		next, err := d.PlanEmployeeMerge(scope, leanEmployee(t, scope, 5, c.Source, c.SourceRevision, c.SourceMerged),
			leanEmployee(t, scope, survivor, c.Survivor, c.SurvivorRevision, c.SurvivorMerged),
			c.ExpectedSource, c.ExpectedSurvivor, c.SourceLive, c.SurvivorLive, c.Teams, leanReason(c.Reason))
		if err == nil {
			if v, e := next.Snapshot(scope); e != nil || v.MergedInto != leanID(survivor) {
				t.Errorf("%+v: the record points to another person: %v", c, e)
			}
		}
		return leanWorkerOf(t, scope, 5, next, err)
	})
}

// leanMembership is an access of the person 5; "" is no account yet.
func leanMembership(t *testing.T, scope kernel.OrgScope, id, person int, account, state, held string,
	revision int64, managed bool) d.Membership {
	t.Helper()
	v := d.MembershipSnapshot{OrgID: scope.OrgID(), ID: leanID(id), EmployeeID: leanID(person), Model: d.ExistingAccount,
		State: d.MembershipState(state), Revision: revision}
	if managed {
		v.Model = d.ManagedAccess
	}
	if account != "" {
		ref, err := d.PersonalAccount(account)
		if managed {
			ref, err = d.ManagedAccount(scope, account)
		}
		if err != nil {
			t.Fatal(err)
		}
		v.Account = ref
	}
	switch v.State {
	case d.MembershipSuspended:
		v.Suspension = d.SuspensionOrigin(held)
	case d.MembershipEnded:
		v.EndReason = d.Offboarded
	}
	membership, err := d.RehydrateMembership(scope, v)
	if err != nil {
		t.Fatal(err)
	}
	return membership
}

func TestLeanEmp0LiveMemberships(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type period struct {
		Person  int
		Account *int
		State   string
	}
	leancontract.Replay(t, "emp0/live-memberships", func(c []period) bool {
		var periods []d.Membership
		for n, p := range c {
			account := ""
			if p.Account != nil {
				account = leanID(300 + *p.Account)
			}
			periods = append(periods, leanMembership(t, scope, 100+n, p.Person, account, p.State, "MANAGER", 4, false))
		}
		err := d.ValidateLiveMemberships(scope, periods)
		if err != nil && !errors.Is(err, d.ErrConflict) {
			t.Fatal(err)
		}
		return err == nil
	})
}

func TestLeanEmp0ManagerOrder(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type in struct {
		Suspend, Self, Same, Reason, Owner bool
		State, Held, Employee              string
		Live                               int64
	}
	leancontract.Replay(t, "emp0/manager-order", func(c in) string {
		actor, expected, action, want := leanID(101), int64(4), d.ManagerReactivate, "ACTIVE"
		if c.Self {
			actor = leanID(100)
		}
		if !c.Same {
			expected = 3
		}
		if c.Suspend {
			action, want = d.ManagerSuspend, "SUSPENDED"
		}
		next, err := d.PlanManagerAccessChange(scope, leanMembership(t, scope, 100, 5, leanID(300), c.State, c.Held,
			4, false), actor,
			expected, action, leanReason(c.Reason), leanEmployee(t, scope, 5, c.Employee, 7, false), c.Live, c.Owner)
		if err != nil {
			return leanEmp0Refusal(t, err)
		}
		if v, err := next.Snapshot(scope); err != nil || string(v.State) != want || v.Suspension == d.ByEmployeeInactivity {
			t.Errorf("%+v: the order left %s by %q: %v", c, v.State, v.Suspension, err)
		}
		return ""
	})
}

func TestLeanEmp0Exit(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type seen struct {
		Revision, EmployeeRevision int64
		State, Employee            string
		Items                      [][2]int64
	}
	type in struct {
		Managed, Terminate, Self, Owner bool
		Expected                        int64
		Seen, Now                       seen
		Flags                           []int
	}
	key := func(n int) string { return "TEAM_LINK:" + leanID(1000+n) }
	leancontract.Replay(t, "emp0/exit", func(c in) string {
		read := func(s seen, managed bool) (d.Membership, d.Employee, []d.HandoverItem) {
			items := []d.HandoverItem{}
			for _, one := range s.Items {
				items = append(items, d.HandoverItem{Key: key(int(one[0])), Revision: one[1]})
			}
			return leanMembership(t, scope, 100, 5, leanID(300), s.State, "MANAGER", s.Revision, managed),
				leanEmployee(t, scope, 5, s.Employee, s.EmployeeRevision, false), items
		}
		// The digest is made from what the reader saw, and the command meets what is there now.
		member, employee, items := read(c.Seen, false)
		digest, err := d.HandoverDigest(scope, member, employee, items)
		if err != nil && len(items) <= d.MaxHandoverItems {
			t.Fatal(err)
		}
		var flags []string
		for _, n := range c.Flags {
			flags = append(flags, key(n))
		}
		member, employee, items = read(c.Now, c.Managed)
		next, err := d.PlanOffboarding(scope, member, employee, c.Expected, c.Terminate, c.Self, digest, flags, items,
			c.Owner)
		if err != nil {
			return leanEmp0Refusal(t, err)
		}
		v, err := next.Snapshot(scope)
		if err != nil || v.State != d.MembershipEnded {
			t.Errorf("%+v: the access is %s: %v", c, v.State, err)
		}
		return string(v.EndReason)
	})
}

func TestLeanEmp0InvitationTime(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type in struct {
		State          string
		Created, Now   int64
		Days, Attempts int
	}
	causes := map[string]string{"EXPIRED": "EXPIRED", "REVOKED": "MANAGER_REVOKED", "SUPERSEDED": "REPLACED",
		"ACCEPTED": "PERSON_ACCEPTED",
		"DECLINED": "PERSON_DECLINED"}
	leancontract.Replay(t, "emp0/invitation-time", func(c in) bool {
		created := time.Unix(c.Created, 0).UTC()
		v := d.InvitationSnapshot{OrgID: scope.OrgID(), ID: leanID(20), EmployeeID: leanID(5),
			MembershipID: leanID(100), IssuerMembershipID: leanID(101),
			OperationID: leanID(21), State: d.InvitationState(c.State), Revision: 1, SettingsRevision: 1,
			ValidityDays: c.Days, FailedAttempts: c.Attempts,
			CreatedAt: created, ExpiresAt: created.Add(time.Duration(c.Days) * 24 * time.Hour), ChangedAt: created,
			Grants: []d.InvitationGrant{{Role: "DRIVER", Scope: "SELF"}}}
		if v.State != d.InvitationPending {
			v.Revision, v.Cause, v.ChangedAt = 2, causes[c.State], v.ExpiresAt
		}
		invitation, err := d.RehydrateInvitation(scope, v)
		if err != nil {
			if !errors.Is(err, d.ErrInvalid) {
				t.Fatal(err)
			}
			return false
		}
		return invitation.UsableAt(scope, time.Unix(c.Now, 0))
	})
}

func TestLeanEmp0ConfirmationTime(t *testing.T) {
	type in struct {
		State         string
		Accepted, Now int64
	}
	leancontract.Replay(t, "emp0/confirmation-time", func(c in) bool {
		admission, err := d.NewAdmission(d.AdmissionState(c.State), time.Unix(c.Accepted, 0))
		if err != nil {
			t.Fatal(err)
		}
		return admission.CanConfirmAt(time.Unix(c.Now, 0))
	})
}

func TestLeanEmp0InvitationRoles(t *testing.T) {
	type in struct {
		Grants  []d.InvitationGrant
		Company bool
	}
	leancontract.Replay(t, "emp0/invitation-roles", func(c in) string {
		manager, err := d.InvitationNeedsConfirmation(c.Grants, c.Company)
		switch {
		case err != nil:
			return "refused"
		case manager:
			return "manager"
		}
		return "alone"
	})
}

// leanDeviceKey names no real key.
var leanDeviceKey = "fp:" + strings.Repeat("a", 64)

func TestLeanEmp0DeviceEnrol(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type in struct {
		Member         string
		Proof, Managed bool
		Limit, Count   int64
	}
	leancontract.Replay(t, "emp0/device-enrol", func(c in) bool {
		device, err := d.EnrollDevice(scope, leanID(200), leanID(201), leanDeviceKey, leanMembership(t, scope, 100, 5,
			leanID(300), c.Member, "MANAGER", 4, c.Managed),
			d.EnrollmentConditions{ProofConfirmed: c.Proof, EnrolledDevices: c.Count, DeviceLimit: c.Limit})
		if err != nil {
			if !errors.Is(err, d.ErrConditions) {
				t.Fatal(err)
			}
			return false
		}
		if v, err := device.Snapshot(scope); err != nil || v.MembershipID != leanID(100) || v.State != d.DeviceEnrolled {
			t.Errorf("%+v: enrolled as %s for %s: %v", c, v.State, v.MembershipID, err)
		}
		return true
	})
}

func TestLeanEmp0DeviceRevoke(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	type in struct {
		Revoked, Why       string
		Revision, Expected int64
		Enrolled           bool
	}
	type out struct {
		Refusal, Revoked string
		Revision         int64
	}
	leancontract.Replay(t, "emp0/device-revoke", func(c in) out {
		held := d.DeviceSnapshot{OrgID: scope.OrgID(), ID: leanID(200), MembershipID: leanID(100),
			DeviceID: leanID(201), Fingerprint: leanDeviceKey,
			State: d.DeviceEnrolled, Revision: c.Revision, Revocation: d.RevocationClass(c.Revoked)}
		if c.Revoked != "" {
			held.State = d.DeviceRevoked
		}
		device, err := d.RehydrateDevice(scope, held)
		if err != nil {
			t.Fatal(err)
		}
		to := d.DeviceRevoked
		if c.Enrolled {
			to = d.DeviceEnrolled
		}
		next, err := device.Transition(scope, c.Expected, to, d.RevocationClass(c.Why))
		if err != nil {
			return out{Refusal: leanEmp0Refusal(t, err)}
		}
		v, err := next.Snapshot(scope)
		if err != nil || v.State != d.DeviceRevoked {
			t.Errorf("%+v: the device is %s: %v", c, v.State, err)
		}
		return out{Revoked: string(v.Revocation), Revision: v.Revision}
	})
}

func TestLeanEmp0Credential(t *testing.T) {
	scope, other := leanEmp0Scope(t, 1), leanEmp0Scope(t, 2)
	type in struct {
		Managed, Home bool
		Kind          string
	}
	leancontract.Replay(t, "emp0/credential", func(c in) string {
		account, err := d.PersonalAccount(leanID(300))
		if c.Managed {
			account, err = d.ManagedAccount(scope, leanID(300))
		}
		if err != nil {
			t.Fatal(err)
		}
		used := scope
		if !c.Home {
			used = other
		}
		reference, err := d.Credential(used, account, d.CredentialKind(c.Kind))
		if err != nil {
			return leanEmp0Refusal(t, err)
		}
		if _, kind, err := reference.Reference(used); err != nil || string(kind) != c.Kind {
			t.Errorf("%+v: the reference says %s: %v", c, kind, err)
		}
		return ""
	})
}
