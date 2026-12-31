package application_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	a "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp7Delegation.lean. It numbers
// people and parts; the company is 1 and the assignment at position n is 700+n.

type emp7Source struct {
	Role   d.Role
	Scope  d.ScopeType
	Target int
}
type emp7Grant struct {
	Company, Member     int
	Role                d.Role
	Scope               d.ScopeType
	Target              int
	Since, Until, Ended int64
	Source              *emp7Source
}

func emp7ID(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n) }
func emp7Time(seconds int64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}
func emp7Scope(t *testing.T) kernel.OrgScope {
	t.Helper()
	id, err := kernel.ParseOrgID(emp7ID(901))
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

// emp7Target is what an assignment stores: the company itself for ORG.
func emp7Target(scope d.ScopeType, target int) string {
	if scope == d.OrgScope {
		return emp7ID(901)
	}
	return emp7ID(target)
}
func emp7Grants(t *testing.T, scope kernel.OrgScope, grants []emp7Grant) []d.Assignment {
	t.Helper()
	all := make([]d.Assignment, 0, len(grants))
	for i, g := range grants {
		if g.Company != 1 {
			t.Fatal("another company", g)
		}
		v := d.AssignmentSnapshot{OrgID: scope.OrgID(), ID: emp7ID(700 + i), MembershipID: emp7ID(g.Member), AssignedBy: emp7ID(9), Role: g.Role, Scope: g.Scope,
			TargetID: emp7Target(g.Scope, g.Target), ValidFrom: emp7Time(g.Since), ValidTo: emp7Time(g.Until), EndedAt: emp7Time(g.Ended), Reason: "synthetic", Revision: 1}
		if g.Ended != 0 {
			v.Revision = 2
		}
		if g.Source != nil {
			v.Delegation = d.DelegationOrigin{ID: v.ID, DelegatorID: v.AssignedBy, Role: g.Source.Role, Scope: g.Source.Scope, TargetID: emp7Target(g.Source.Scope, g.Source.Target)}
		}
		assignment, err := d.RehydrateAssignment(scope, v)
		if err != nil {
			t.Fatalf("%+v: %v", g, err)
		}
		all = append(all, assignment)
	}
	return all
}

func TestLeanContractEmp7DelegationAdmit(t *testing.T) {
	type ask struct {
		Assignment, Substitute int
		Role                   d.Role
		Scope                  d.ScopeType
		Target                 int
		Since, Until           int64
	}
	type in struct {
		Now  int64
		Days int
		Held []emp7Grant
		Ask  ask
	}
	type out struct {
		Answer string
		Since  int64
	}
	scope := emp7Scope(t)
	leancontract.Replay(t, "emp7/delegation-admit", func(c in) out {
		facts := a.DelegationFacts{Own: emp7Grants(t, scope, c.Held), MaximumDays: c.Days, Now: emp7Time(c.Now)}
		since, err := facts.Admit(scope, emp7ID(1), a.DelegationCreateInput{OperationID: emp7ID(800), AssignmentID: emp7ID(700 + c.Ask.Assignment),
			MembershipID: emp7ID(c.Ask.Substitute), Role: c.Ask.Role, Scope: c.Ask.Scope, TargetID: emp7Target(c.Ask.Scope, c.Ask.Target),
			ValidFrom: emp7Time(c.Ask.Since), ValidTo: emp7Time(c.Ask.Until), Reason: "synthetic"})
		for answer, refusal := range map[string]error{"SELF": d.ErrDelegationSelf, "EXCEEDS": d.ErrDelegationExceeds, "INVALID": d.ErrDelegationInvalid, "TOO_LONG": d.ErrDelegationTooLong} {
			if errors.Is(err, refusal) {
				return out{Answer: answer}
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		return out{Answer: "STARTS", Since: since.Unix()}
	})
}

func TestLeanContractEmp7RolesToGive(t *testing.T) {
	type in struct {
		Now    int64
		Grants []emp7Grant
	}
	type out struct {
		Gives []string
		Ends  bool
	}
	// The order of the model.
	roles := []d.Role{d.Owner, d.Admin, d.FleetManager, d.Supervisor, d.Finance, d.Approver, d.Driver, d.OperationsStaff, d.Auditor,
		d.StationAdmin, d.StationManager, d.StationAttendant, d.DataManager}
	scope := emp7Scope(t)
	leancontract.Replay(t, "emp7/roles-to-give", func(c in) out {
		grants, now := emp7Grants(t, scope, c.Grants), emp7Time(c.Now)
		_, given, err := d.ContextHints(scope, emp7ID(1), grants, now, true)
		if err != nil {
			t.Fatal(err)
		}
		told := map[d.ContextGrant]bool{}
		for _, g := range given {
			told[g] = true
		}
		got := out{Gives: []string{}, Ends: a.DelegationFacts{Own: grants, Now: now}.AssignsRoles(scope, emp7ID(1))}
		for _, role := range roles {
			for _, kind := range []d.ScopeType{d.OrgScope, d.SelfScope} {
				if told[d.ContextGrant{Role: role, Scope: kind}] {
					got.Gives = append(got.Gives, string(role)+"/"+string(kind))
				}
			}
		}
		if len(got.Gives) != len(given) {
			t.Errorf("a role that the model does not know: %v", given)
		}
		return got
	})
}

func TestLeanContractEmp7DelegationState(t *testing.T) {
	type in struct {
		Since, Until, Ended, Now int64
		Standing                 bool
	}
	leancontract.Replay(t, "emp7/delegation-state", func(c in) a.DelegationState {
		return a.StateAt(emp7Time(c.Since), emp7Time(c.Until), emp7Time(c.Ended), emp7Time(c.Now), c.Standing)
	})
}
