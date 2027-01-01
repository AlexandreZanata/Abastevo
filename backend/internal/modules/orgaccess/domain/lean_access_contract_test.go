package domain_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The cases of contracts/lean/Abastevo/Rules/Access.lean and AccessCatalog.lean.
// The model numbers people, companies and parts; leanID gives each one an identifier.

func leanID(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n)
}

func leanTime(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}

// leanCompany is the identifier of company n, apart from people and parts.
func leanCompany(n int) string { return leanID(900 + n) }

type leanSource struct {
	Role   d.Role
	Scope  d.ScopeType
	Target int
}
type leanGrant struct {
	Company, Member     int
	Role                d.Role
	Scope               d.ScopeType
	Target              int
	Since, Until, Ended int64
	Source              *leanSource
}

func (g leanGrant) assignment(t *testing.T, number int) d.Assignment {
	t.Helper()
	scope := assignmentScope(t, leanCompany(g.Company))
	snapshot := d.AssignmentSnapshot{OrgID: scope.OrgID(), ID: leanID(700 + number), MembershipID: leanID(g.Member), AssignedBy: leanID(9),
		Role: g.Role, Scope: g.Scope, TargetID: leanTarget(g.Scope, g.Target, g.Company), ValidFrom: leanTime(g.Since), ValidTo: leanTime(g.Until),
		EndedAt: leanTime(g.Ended), Reason: "synthetic access", Revision: 1}
	if g.Ended != 0 {
		snapshot.Revision = 2
	}
	if g.Source != nil {
		snapshot.Delegation = d.DelegationOrigin{ID: snapshot.ID, DelegatorID: snapshot.AssignedBy, Role: g.Source.Role, Scope: g.Source.Scope,
			TargetID: leanTarget(g.Source.Scope, g.Source.Target, g.Company)}
	}
	assignment, err := d.RehydrateAssignment(scope, snapshot)
	if err != nil {
		t.Fatalf("%+v: %v", g, err)
	}
	return assignment
}

// leanTarget is what an assignment stores: the company itself for ORG.
func leanTarget(scope d.ScopeType, target, company int) string {
	if scope == d.OrgScope {
		return leanCompany(company)
	}
	return leanID(target)
}

func TestLeanAccessCovering(t *testing.T) {
	type record struct {
		Company, Author, Assignee, Driver int
		Side                              d.AgreementParty
		StationLive                       bool
		GivenRole                         d.Role
		Unit, CostCentre, Asset           int
		Teams                             []int
		List                              bool
	}
	type in struct {
		Permission d.Permission
		Now        int64
		Record     record
		Grants     []leanGrant
	}
	type out struct {
		Answer string
		Roles  []d.Role
	}
	scope := assignmentScope(t, leanCompany(1))
	leancontract.Replay(t, "access/covering", func(c in) out {
		company, err := kernel.ParseOrgID(leanCompany(c.Record.Company))
		if err != nil {
			t.Fatal(err)
		}
		r := c.Record
		facts := d.ResourceFacts{OrgID: company, ID: leanID(500), AuthoredBy: leanID(r.Author), AssignedTo: leanID(r.Assignee), TripDriver: leanID(r.Driver),
			AgreementSide: r.Side, StationAuthorityLive: r.StationLive, RequestedRole: r.GivenRole,
			UnitID: leanID(r.Unit), CostCentreID: leanID(r.CostCentre), AssetID: leanID(r.Asset), Collection: r.List}
		if r.List {
			facts.ID = leanCompany(1)
		}
		for _, team := range r.Teams {
			facts.Teams = append(facts.Teams, leanID(team))
		}
		var grants []d.Assignment
		for i, g := range c.Grants {
			grants = append(grants, g.assignment(t, i))
		}
		rules, err := d.CoveringRules(scope, leanID(1), grants, c.Permission, facts, leanTime(c.Now))
		got := out{Roles: []d.Role{}}
		switch {
		case errors.Is(err, d.ErrResourceNotFound):
			got.Answer = "NOT_FOUND"
		case errors.Is(err, d.ErrAssignmentScope):
			got.Answer = "BROKEN"
		case errors.Is(err, d.ErrPermissionDenied):
			got.Answer = "DENIED"
		case err != nil:
			t.Fatalf("%+v: %v", c, err)
		default:
			got.Answer = "COVERED"
			for _, rule := range rules {
				got.Roles = append(got.Roles, rule.Role())
			}
		}
		return got
	})
}

func TestLeanAccessCatalog(t *testing.T) {
	type in struct{ Permission d.Permission }
	type cell struct {
		Role     d.Role
		Coverage string
		Needs    []d.Requirement
	}
	type out struct {
		Delegable bool
		Cells     []cell
	}
	common := map[d.Requirement]bool{d.ActiveMembership: true, d.LiveScopedAssignment: true, d.OrganizationAndPlan: true, d.RecordRules: true}
	names := map[d.Coverage]string{d.Denied: "DENIED", d.AssignedScope: "ASSIGNED_SCOPE", d.OwnRecords: "OWN_RECORDS"}
	catalog, seen := d.SystemCatalog(), map[d.Permission]bool{}
	leancontract.Replay(t, "access/catalog", func(c in) out {
		seen[c.Permission] = true
		got := out{Delegable: d.Delegable(c.Permission)}
		for _, role := range leanRoles() {
			rule, err := catalog.Lookup(role, c.Permission)
			if err != nil {
				t.Fatal(c.Permission, role, err)
			}
			one, four := cell{Role: role, Coverage: names[rule.Coverage()], Needs: []d.Requirement{}}, 0
			for _, need := range rule.Requirements() {
				if common[need] {
					four++
				} else {
					one.Needs = append(one.Needs, need)
				}
			}
			if rule.Coverage() != d.Denied && four != 4 {
				t.Errorf("%s %s lost one of the four conditions: %v", c.Permission, role, rule.Requirements())
			}
			got.Cells = append(got.Cells, one)
		}
		return got
	})
	if len(seen) != len(catalog.Permissions()) {
		t.Errorf("the contract has %d rights, the code %d", len(seen), len(catalog.Permissions()))
	}
}

// leanRoles is every role, in the order of the model.
func leanRoles() []d.Role {
	return []d.Role{d.Owner, d.Admin, d.FleetManager, d.Supervisor, d.Finance, d.Approver, d.Driver, d.OperationsStaff, d.Auditor,
		d.StationAdmin, d.StationManager, d.StationAttendant, d.DataManager}
}

func TestLeanAccessAssign(t *testing.T) {
	type in struct {
		Giver []d.Role
		Scope d.ScopeType
	}
	leancontract.Replay(t, "access/assign", func(c in) []d.Role {
		got := []d.Role{}
		for _, role := range leanRoles() {
			if d.CanAssignScopedRole(d.SystemCatalog(), c.Giver, role, c.Scope) {
				got = append(got, role)
			}
		}
		return got
	})
}

func TestLeanAccessOwnRoles(t *testing.T) {
	type in struct {
		Actor, Target int
		Roles         []d.Role
		Reduction     bool
	}
	leancontract.Replay(t, "access/own-roles", func(c in) bool {
		return d.CanModifyAssignment(leanID(c.Actor), leanID(c.Target), c.Roles, c.Reduction)
	})
}

func TestLeanAccessDelegationPeriod(t *testing.T) {
	type in struct {
		From, To, Now int64
		Days          int
	}
	leancontract.Replay(t, "access/delegation-period", func(c in) string {
		switch err := d.DelegationPeriod(leanTime(c.From), leanTime(c.To), leanTime(c.Now), c.Days); {
		case err == nil:
			return "OK"
		case errors.Is(err, d.ErrDelegationTooLong):
			return "TOO_LONG"
		case errors.Is(err, d.ErrDelegationInvalid):
			return "INVALID"
		default:
			return err.Error()
		}
	})
}

func TestLeanAccessDelegationWithin(t *testing.T) {
	type in struct {
		Role         d.Role
		SourceScope  d.ScopeType
		SourceTarget int
		Scope        d.ScopeType
		Target       int
	}
	leancontract.Replay(t, "access/delegation-within", func(c in) []d.Role {
		source := d.DelegationOrigin{ID: leanID(700), DelegatorID: leanID(9), Role: c.Role, Scope: c.SourceScope, TargetID: leanTarget(c.SourceScope, c.SourceTarget, 1)}
		got := []d.Role{}
		for _, role := range leanRoles() {
			if d.WithinDelegation(source, role, c.Scope, leanTarget(c.Scope, c.Target, 1)) {
				got = append(got, role)
			}
		}
		return got
	})
}
