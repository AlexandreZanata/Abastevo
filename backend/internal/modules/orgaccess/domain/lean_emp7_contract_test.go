package domain_test

import (
	"errors"
	"fmt"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The cases of contracts/lean/Abastevo/Rules/Emp7Reach.lean and
// Emp7Delegation.lean. People, parts and grants are read as in
// lean_access_contract_test.go: the member of every case is number 1.

func leanGrants(t *testing.T, grants []leanGrant) []d.Assignment {
	t.Helper()
	all := make([]d.Assignment, 0, len(grants))
	for i, g := range grants {
		all = append(all, g.assignment(t, i))
	}
	return all
}

func TestLeanContractEmp7ListReach(t *testing.T) {
	type in struct {
		Permission d.Permission
		Now        int64
		Grants     []leanGrant
	}
	type out struct {
		Answer                            string
		Units, CostCentres, Assets, Teams []int
	}
	numbers := func(ids []string) []int {
		n := make([]int, len(ids))
		for i, id := range ids {
			if _, err := fmt.Sscanf(id[len(id)-12:], "%d", &n[i]); err != nil {
				t.Fatal(id, err)
			}
		}
		return n
	}
	scope := assignmentScope(t, leanCompany(1))
	list := d.ResourceFacts{OrgID: scope.OrgID(), ID: leanCompany(1), Collection: true}
	leancontract.Replay(t, "emp7/list-reach", func(c in) out {
		reach, err := d.CollectionReach(scope, leanID(1), leanGrants(t, c.Grants), c.Permission, list, leanTime(c.Now))
		got := out{Answer: "PART", Units: numbers(reach.Units), CostCentres: numbers(reach.CostCentres), Assets: numbers(reach.Assets), Teams: numbers(reach.Teams)}
		switch {
		case errors.Is(err, d.ErrPermissionDenied):
			got.Answer = "DENIED"
		case err != nil:
			t.Fatalf("%+v: %v", c, err)
		case reach.All:
			got.Answer = "ALL"
		}
		return got
	})
}

func TestLeanContractEmp7PanelRights(t *testing.T) {
	type in struct {
		Fresh  bool
		Now    int64
		Grants []leanGrant
	}
	type out struct{ Whole, Partial []d.Permission }
	scope := assignmentScope(t, leanCompany(1))
	// The rights of a list, in the order of the model; the panel is told of others too.
	lists := []d.Permission{"fleet.asset.read", "fleet.asset.manage", "fleet.asset.assign", "fleet.reservation.manage", "meter.reading.correct", "trip.mission.manage",
		"trip.trip.read", "trip.trip.review", "trip.trip.close_for_other", "fuel.fueling.review", "exp.expense.review", "check.incident.manage", "auth.delegation.manage"}
	known := map[d.Permission]bool{}
	for _, p := range lists {
		known[p] = true
	}
	leancontract.Replay(t, "emp7/panel-rights", func(c in) out {
		grants := leanGrants(t, c.Grants)
		whole, _, err := d.ContextHints(scope, leanID(1), grants, leanTime(c.Now), c.Fresh)
		if err != nil {
			t.Fatal(err)
		}
		part, err := d.ScopedHints(scope, leanID(1), grants, leanTime(c.Now), c.Fresh)
		if err != nil {
			t.Fatal(err)
		}
		got, told := out{Whole: []d.Permission{}, Partial: []d.Permission{}}, map[d.Permission]int{}
		for _, p := range whole {
			told[p] |= 1
		}
		for _, p := range part {
			if !known[p] {
				t.Errorf("a partial right that the model does not know: %s", p)
			}
			told[p] |= 2
		}
		for _, p := range lists {
			if told[p]&1 != 0 {
				got.Whole = append(got.Whole, p)
			}
			if told[p]&2 != 0 {
				got.Partial = append(got.Partial, p)
			}
		}
		return got
	})
}

func TestLeanContractEmp7DelegationUse(t *testing.T) {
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
		Own         bool
		Used        []int
		OwnCompany  bool
		UsedCompany []int
	}
	scope := assignmentScope(t, leanCompany(1))
	leancontract.Replay(t, "emp7/delegation-use", func(c in) out {
		r := c.Record
		if r.Company != 1 || r.StationLive || len(r.Teams) != 0 || r.List {
			t.Fatalf("a record that this test does not build: %+v", r)
		}
		facts := d.ResourceFacts{OrgID: scope.OrgID(), ID: leanID(500), AuthoredBy: leanID(r.Author), AssignedTo: leanID(r.Assignee), TripDriver: leanID(r.Driver),
			AgreementSide: r.Side, RequestedRole: r.GivenRole, UnitID: leanID(r.Unit), CostCentreID: leanID(r.CostCentre), AssetID: leanID(r.Asset)}
		grants, now := leanGrants(t, c.Grants), leanTime(c.Now)
		positions := func(used []d.DelegationOrigin) []int {
			at := []int{}
			for _, origin := range used {
				for i := range c.Grants {
					if origin.ID == leanID(700+i) {
						at = append(at, i)
					}
				}
			}
			if len(at) != len(used) {
				t.Fatal("a delegation that nobody gave", used)
			}
			return at
		}
		_, err := d.CoveringRules(scope, leanID(1), d.OwnAssignments(grants), c.Permission, facts, now)
		if err != nil && !errors.Is(err, d.ErrPermissionDenied) {
			t.Fatal(err)
		}
		used, failed := d.CoveringDelegations(scope, leanID(1), grants, c.Permission, facts, now)
		whole, by, refused := d.WholeCompany(scope, leanID(1), grants, c.Permission, now)
		if failed != nil || refused != nil {
			t.Fatal(failed, refused)
		}
		// The union of both is what the whole list of assignments covers.
		_, all := d.CoveringRules(scope, leanID(1), grants, c.Permission, facts, now)
		if (all == nil) != (err == nil || len(used) > 0) {
			t.Errorf("%+v: the rights do not add up", c)
		}
		return out{Own: err == nil, Used: positions(used), OwnCompany: whole, UsedCompany: positions(by)}
	})
}
