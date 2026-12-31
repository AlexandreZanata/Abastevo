package domain_test

import (
	"errors"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Access.lean, over the decision of Access.lean.

func leanAssignments(t *testing.T, grants []leanGrant) []d.Assignment {
	t.Helper()
	list := make([]d.Assignment, len(grants))
	for i, g := range grants {
		list[i] = g.assignment(t, i)
	}
	return list
}

func leanCovered(t *testing.T, grants []d.Assignment, permission d.Permission, facts d.ResourceFacts, now int64) bool {
	t.Helper()
	_, err := d.CoveringRules(assignmentScope(t, leanCompany(1)), leanID(1), grants, permission, facts, leanTime(now))
	if err != nil && !errors.Is(err, d.ErrPermissionDenied) {
		t.Fatal(permission, err)
	}
	return err == nil
}

func TestLeanEmp2SelfAsset(t *testing.T) {
	type in struct {
		Permission d.Permission
		Assignee   int
		Now        int64
		Grants     []leanGrant
	}
	type out struct{ Candidate, Covered bool }
	scope := assignmentScope(t, leanCompany(1))
	leancontract.Replay(t, "emp2/self-asset", func(c in) out {
		grants := leanAssignments(t, c.Grants)
		candidate, err := d.SelfCandidate(scope, leanID(1), grants, c.Permission, leanTime(c.Now))
		if err != nil {
			t.Fatal(err)
		}
		asset := d.ResourceFacts{OrgID: scope.OrgID(), ID: leanID(51), AssetID: leanID(51), AssignedTo: leanID(c.Assignee)}
		return out{Candidate: candidate, Covered: leanCovered(t, grants, c.Permission, asset, c.Now)}
	})
}

func TestLeanEmp2ScopeWithin(t *testing.T) {
	type in struct {
		Outer, Inner             d.ScopeType
		OuterTarget, InnerTarget int
	}
	leancontract.Replay(t, "emp2/scope-within", func(c in) bool {
		return d.ScopeWithin(c.Outer, leanTarget(c.Outer, c.OuterTarget, 1), c.Inner, leanTarget(c.Inner, c.InnerTarget, 1))
	})
}

// An export asks for two rights over the company itself, and only among the roles that the person holds.
func TestLeanEmp2ExportRights(t *testing.T) {
	type in struct {
		Read   d.Permission
		Now    int64
		Grants []leanGrant
	}
	type out struct{ Run, Read bool }
	scope := assignmentScope(t, leanCompany(1))
	company := d.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	leancontract.Replay(t, "emp2/export-rights", func(c in) out {
		own := d.OwnAssignments(leanAssignments(t, c.Grants))
		return out{Run: leanCovered(t, own, "rpt.export.run", company, c.Now), Read: leanCovered(t, own, c.Read, company, c.Now)}
	})
}
