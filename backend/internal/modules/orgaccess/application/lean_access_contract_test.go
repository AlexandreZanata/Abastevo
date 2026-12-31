package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	m "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	a "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	o "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/AccessGate.lean.
func TestLeanAccessGate(t *testing.T) {
	type in struct {
		SignedIn               bool
		Membership             m.MembershipState
		Employed, ManagedOnWeb bool
		Company                o.State
		Effect                 string
		Right                  bool
		Target                 string
		Proof, Plan, Record    string
	}
	effects := map[string]a.Effect{"READ": a.Read, "OPERATIONAL_WRITE": a.OperationalWrite, "CONFIGURATION_WRITE": a.ConfigurationWrite,
		"REDUCE_ACCESS": a.ReduceAccess, "REGULARIZE_PLAN": a.RegularizePlan, "RESTORE_ORGANIZATION": a.RestoreOrganization, "RETAINED_EXPORT": a.RetainedExport}
	answers := map[string]error{"ALLOWED": nil, "UNAUTHENTICATED": a.ErrUnauthenticated, "NOT_FOUND": a.ErrNoMembership,
		"MEMBERSHIP_SUSPENDED": a.ErrMembershipSuspended, "ORG_SETUP_INCOMPLETE": a.ErrSetupIncomplete, "ORG_SUSPENDED": a.ErrOrgSuspended,
		"ORG_ARCHIVED": a.ErrOrgArchived, "FORBIDDEN": d.ErrPermissionDenied, "RECORD_NOT_FOUND": d.ErrResourceNotFound,
		"FRESH_AUTH_REQUIRED": a.ErrFreshAuthRequired, "ENTITLEMENT_REQUIRED": a.ErrEntitlementRequired, "LIMIT_REACHED": a.ErrLimitReached,
		"SELF_APPROVAL": a.ErrSelfApproval, "PERIOD_LOCKED": a.ErrPeriodLocked}
	leancontract.Replay(t, "access/gate", func(c in) string {
		f := setup(t)
		effect, known := effects[c.Effect]
		if !known {
			t.Fatal("unknown effect", c.Effect)
		}
		f.policy = a.Policy{Permission: "trip.trip.review", Capability: "operations", Effect: effect}
		if effect == a.RetainedExport {
			f.policy.Permission, f.policy.Fresh = "rpt.export.run", true
		}
		actor := a.Actor{AccountID: account, Channel: "android", ContributorID: member, DeviceKeyID: employee}
		if c.ManagedOnWeb {
			actor, f.source.value.Model = a.Actor{AccountID: account, Channel: "web"}, m.ManagedAccess
		}
		if !c.SignedIn {
			actor.AccountID = ""
		}
		if f.source.value.MembershipState = c.Membership; c.Membership == "" {
			f.source.err = a.ErrNotFound
		}
		if !c.Employed {
			f.source.value.EmployeeState = m.EmployeeTerminated
		}
		f.source.value.OrganizationState = c.Company
		switch {
		case !c.Right:
			f.source.value.Assignments = []d.Assignment{leanRole(t, f.scope, d.Auditor, d.OrgScope)}
		case c.Target == "OUTSIDE":
			f.source.value.Assignments = []d.Assignment{leanRole(t, f.scope, d.FleetManager, d.SelfScope)}
		}
		switch c.Target {
		case "MISSING":
			f.resource.err = a.ErrNotFound
		case "FOREIGN":
			f.resource.value.OrgID, _ = kernel.ParseOrgID(member)
		}
		for _, one := range []struct {
			name string
			into *error
		}{{c.Proof, &f.proof.err}, {c.Plan, &f.capability.err}, {c.Record, &f.records.err}} {
			answer, known := answers[one.name]
			if !known {
				t.Fatal("unknown answer", one.name)
			}
			*one.into = answer
		}
		ctx, finish := a.BeginRequest(t.Context())
		defer finish()
		pending, err := f.service.Prepare(ctx, f.scope, actor, f.policy, f.resource)
		if err == nil {
			_, err = f.service.Complete(ctx, pending, f.proof)
		}
		if err == nil {
			return "ALLOWED"
		}
		for name, answer := range answers {
			if answer != nil && errors.Is(err, answer) {
				return name
			}
		}
		return err.Error()
	})
}

func leanRole(t *testing.T, scope kernel.OrgScope, role d.Role, reach d.ScopeType) d.Assignment {
	t.Helper()
	on := scope.OrgID().String()
	if reach == d.SelfScope {
		on = member
	}
	assignment, err := d.RehydrateAssignment(scope, d.AssignmentSnapshot{OrgID: scope.OrgID(), ID: target, MembershipID: member, AssignedBy: employee,
		Role: role, Scope: reach, TargetID: on, ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Reason: "synthetic authority", Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	return assignment
}

func TestLeanAccessFreshPolicy(t *testing.T) {
	type in struct {
		Permission d.Permission
		AsksFresh  bool
	}
	leancontract.Replay(t, "access/fresh-policy", func(c in) bool {
		return a.Policy{Permission: c.Permission, Capability: "operations", Effect: a.ConfigurationWrite, Fresh: c.AsksFresh}.Validate() == nil
	})
}
