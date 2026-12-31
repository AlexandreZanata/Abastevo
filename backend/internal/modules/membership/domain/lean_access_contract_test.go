package domain_test

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Access.lean: true is a refusal.
func TestLeanAccessOwnerProtection(t *testing.T) {
	type in struct{ ActorOwner, TargetOwner bool }
	leancontract.Replay(t, "access/owner-protection", func(c in) bool {
		return d.CheckOwnerProtection(c.ActorOwner, c.TargetOwner) == d.ErrOwnerProtected
	})
}

// The model is contracts/lean/Abastevo/Rules/AccessMembership.lean.
func TestLeanAccessMembershipMove(t *testing.T) {
	const org, id, person, account = "7b0e2a54-0000-4000-8000-000000000001", "7b0e2a54-0000-4000-8000-000000000002",
		"7b0e2a54-0000-4000-8000-000000000003", "7b0e2a54-0000-4000-8000-000000000004"
	orgID, err := kernel.ParseOrgID(org)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(orgID)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := d.PersonalAccount(account)
	if err != nil {
		t.Fatal(err)
	}
	type in struct {
		From, To, Held, Employee, Pause, Why                           string
		Protected, Reviewed, Reason, Admitted, Confirmed, FromRegister bool
		Roles                                                          int64
	}
	leancontract.Replay(t, "access/membership-move", func(c in) string {
		employee, err := d.RehydrateEmployee(scope, d.EmployeeSnapshot{OrgID: orgID, ID: person, State: d.EmployeeState(c.Employee), Revision: 1})
		if err != nil {
			t.Fatal(err)
		}
		held := d.MembershipSnapshot{OrgID: orgID, ID: id, EmployeeID: person, Account: ref, Model: d.ExistingAccount, State: d.MembershipState(c.From), Revision: 4}
		switch held.State {
		case d.MembershipSuspended:
			held.Suspension = d.SuspensionOrigin(c.Held)
		case d.MembershipEnded:
			held.EndReason = d.Offboarded
		}
		membership, err := d.RehydrateMembership(scope, held)
		if err != nil {
			t.Fatal(err)
		}
		next, err := membership.Transition(scope, 4, d.MembershipState(c.To), d.MembershipConditions{Employee: employee, AdmissionConfirmed: c.Admitted,
			ConfirmationSatisfied: c.Confirmed, LiveRoleAssignments: c.Roles, OwnershipProtected: c.Protected, ResponsibilitiesReviewed: c.Reviewed,
			ReasonRecorded: c.Reason, Suspension: d.SuspensionOrigin(c.Pause), EmployeeStateChange: c.FromRegister, EndReason: d.EndReason(c.Why)})
		switch {
		case errors.Is(err, d.ErrEnded):
			return "ended"
		case errors.Is(err, d.ErrTransition):
			return "transition"
		case errors.Is(err, d.ErrConditions):
			return "conditions"
		case err != nil:
			t.Fatal(err)
		}
		// What is stored must be a membership that the server reads again.
		value, err := next.Snapshot(scope)
		if err != nil || string(value.State) != c.To || value.Revision != 5 {
			t.Errorf("%+v: the move left %s at revision %d: %v", c, value.State, value.Revision, err)
		}
		if _, err := d.RehydrateMembership(scope, value); err != nil {
			t.Errorf("%+v: the move left a membership that cannot be stored: %v", c, err)
		}
		return ""
	})
}
