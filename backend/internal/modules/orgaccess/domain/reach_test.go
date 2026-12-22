package domain_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// B-BR-EMP-700: the reach of a list is exactly the set of rows whose own facts
// the same grants cover, for every role, permission, scope and pair of grants.
func TestCollectionReachMatchesTheCoverageOfEveryRow(t *testing.T) {
	s := assignmentScope(t, "7b0e2a54-0000-4000-8000-000000000301")
	org := s.OrgID().String()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	const (
		member = "7b0e2a54-0000-4000-8000-000000000601"
		author = "7b0e2a54-0000-4000-8000-000000000602"
		record = "7b0e2a54-0000-4000-8000-000000000901"
		unitA  = "7b0e2a54-0000-4000-8000-0000000000a1"
		unitB  = "7b0e2a54-0000-4000-8000-0000000000a2"
		centre = "7b0e2a54-0000-4000-8000-0000000000b1"
		asset  = "7b0e2a54-0000-4000-8000-0000000000c1"
		team   = "7b0e2a54-0000-4000-8000-0000000000d1"
	)
	rehydrate := func(role d.Role, scope d.ScopeType, target string, from, to, ended time.Time) (d.Assignment, error) {
		v := d.AssignmentSnapshot{OrgID: s.OrgID(), ID: record, MembershipID: member, AssignedBy: author, Role: role, Scope: scope, TargetID: target,
			ValidFrom: from, ValidTo: to, EndedAt: ended, Reason: "synthetic reach", Revision: 1}
		if !ended.IsZero() {
			v.Revision = 2
		}
		return d.RehydrateAssignment(s, v)
	}
	grant := func(role d.Role, scope d.ScopeType, target string, from, to, ended time.Time) d.Assignment {
		t.Helper()
		a, err := rehydrate(role, scope, target, from, to, ended)
		if err != nil {
			t.Fatal(role, scope, err)
		}
		return a
	}
	hourAgo, never := now.Add(-time.Hour), time.Time{}
	rows := []d.ResourceFacts{
		{UnitID: unitA, AssetID: asset}, {UnitID: unitB, CostCentreID: centre}, {UnitID: unitB, Teams: []string{team}}, {AssetID: asset}, {},
		{UnitID: unitA, CostCentreID: centre, AssetID: asset, Teams: []string{team}},
	}
	inside := func(r d.Reach, row d.ResourceFacts) bool {
		return r.All || slices.Contains(r.Units, row.UnitID) || slices.Contains(r.CostCentres, row.CostCentreID) || slices.Contains(r.Assets, row.AssetID) ||
			slices.ContainsFunc(row.Teams, func(id string) bool { return slices.Contains(r.Teams, id) })
	}
	list := d.ResourceFacts{OrgID: s.OrgID(), ID: org, Collection: true}
	scopes := map[d.ScopeType]string{d.OrgScope: org, d.UnitScope: unitA, d.CostCentreScope: centre, d.AssetScope: asset, d.TeamScope: team, d.SelfScope: member}
	permissions := []d.Permission{"fleet.asset.read", "meter.reading.correct", "trip.trip.review", "trip.trip.close_for_other", "trip.mission.manage", "fuel.fueling.review", "exp.expense.review", "check.incident.manage"}
	opened, refused := 0, 0
	for _, info := range d.SystemCatalog().Roles() {
		for scope, target := range scopes {
			for second, secondTarget := range scopes {
				first, err := rehydrate(info.Key, scope, target, hourAgo, never, never)
				if err != nil {
					continue // The catalog gives this role no such scope.
				}
				grants := []d.Assignment{first}
				if second != d.OrgScope {
					grants = append(grants, grant(d.Approver, second, secondTarget, hourAgo, never, never))
				}
				for _, permission := range permissions {
					reach, err := d.CollectionReach(s, member, grants, permission, list, now)
					if (err == nil) == reach.Empty() {
						t.Fatal("a reach is refused exactly when it is empty", info.Key, scope, permission, err)
					}
					if err != nil && !errors.Is(err, d.ErrPermissionDenied) {
						t.Fatal("refusal", err)
					}
					for _, row := range rows {
						// Another person's record, so an own-records rule never counts.
						row.OrgID, row.ID, row.AuthoredBy = s.OrgID(), record, author
						_, err := d.CoveringRules(s, member, grants, permission, row, now)
						if covered := err == nil; covered != inside(reach, row) {
							t.Fatalf("%s %s+%s %s: row %+v covered %v, reach %+v", info.Key, scope, second, permission, row, covered, reach)
						} else if covered {
							opened++
						} else {
							refused++
						}
					}
				}
			}
		}
	}
	if opened == 0 || refused == 0 {
		t.Fatal("the matrix never separated rows", opened, refused)
	}

	// Two grants add up, sorted and once each.
	reach, err := d.CollectionReach(s, member, []d.Assignment{grant(d.Admin, d.UnitScope, unitB, hourAgo, never, never), grant(d.Supervisor, d.UnitScope, unitA, hourAgo, never, never), grant(d.FleetManager, d.UnitScope, unitB, hourAgo, never, never)}, "trip.trip.review", list, now)
	if err != nil || !slices.Equal(reach.Units, []string{unitA, unitB}) || reach.All {
		t.Fatal("sum of grants", reach, err)
	}
	if other, err := d.CollectionReach(s, member, []d.Assignment{grant(d.Admin, d.UnitScope, unitB, hourAgo, never, never)}, "trip.trip.review", list, now); err != nil || reach.Equal(other) || !other.Equal(other) {
		t.Fatal("different reaches compare equal", err)
	}
	// Ended, expired, future and foreign grants reach nothing.
	past, future := now.Add(-time.Minute), now.Add(time.Hour)
	for name, a := range map[string]d.Assignment{
		"ended": grant(d.Admin, d.UnitScope, unitA, hourAgo, never, past), "expired": grant(d.Admin, d.UnitScope, unitA, hourAgo, past, never), "future": grant(d.Admin, d.UnitScope, unitA, future, never, never),
	} {
		if _, err := d.CollectionReach(s, member, []d.Assignment{a}, "trip.trip.review", list, now); !errors.Is(err, d.ErrPermissionDenied) {
			t.Error(name, err)
		}
	}
	if _, err := d.CollectionReach(s, author, []d.Assignment{grant(d.Admin, d.UnitScope, unitA, hourAgo, never, never)}, "trip.trip.review", list, now); !errors.Is(err, d.ErrPermissionDenied) {
		t.Error("another member's grant", err)
	}

	// Without the mark an organization root stays closed to a structural grant,
	// and the mark is valid only on the bare root.
	root := d.ResourceFacts{OrgID: s.OrgID(), ID: org}
	unitGrant := []d.Assignment{grant(d.Admin, d.UnitScope, unitA, hourAgo, never, never)}
	if _, err := d.CoveringRules(s, member, unitGrant, "trip.trip.review", root, now); !errors.Is(err, d.ErrPermissionDenied) {
		t.Error("an unmarked root opened", err)
	}
	if _, err := d.CollectionReach(s, member, unitGrant, "trip.trip.review", root, now); !errors.Is(err, d.ErrAssignmentInvalid) {
		t.Error("a reach of an unmarked root", err)
	}
	for name, change := range map[string]func(*d.ResourceFacts){
		"one record": func(v *d.ResourceFacts) { v.ID = record }, "author": func(v *d.ResourceFacts) { v.AuthoredBy = member }, "assignee": func(v *d.ResourceFacts) { v.AssignedTo = member },
		"unit": func(v *d.ResourceFacts) { v.UnitID = unitA }, "centre": func(v *d.ResourceFacts) { v.CostCentreID = centre }, "asset": func(v *d.ResourceFacts) { v.AssetID = asset },
		"team": func(v *d.ResourceFacts) { v.Teams = []string{team} }, "driver": func(v *d.ResourceFacts) { v.TripDriver = member },
	} {
		facts := list
		change(&facts)
		if facts.Validate(s) == nil {
			t.Error("a list accepted a row's fact", name)
		}
	}
	if _, err := root.WithStructure(s, list); !errors.Is(err, d.ErrAssignmentInvalid) {
		t.Error("a structure lookup turned a root into a list", err)
	}
}

// B-BR-EMP-701: a permission is whole or partial, never both, and the write
// controls need fresh proof in both forms.
func TestScopedHintsNeverRepeatAWholePermission(t *testing.T) {
	s := assignmentScope(t, "7b0e2a54-0000-4000-8000-000000000301")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	const member, unit = "7b0e2a54-0000-4000-8000-000000000601", "7b0e2a54-0000-4000-8000-0000000000a1"
	grant := func(role d.Role, scope d.ScopeType, target string) d.Assignment {
		t.Helper()
		a, err := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: unit, MembershipID: member, AssignedBy: member, Role: role, Scope: scope, TargetID: target, ValidFrom: now.Add(-time.Hour), Reason: "synthetic hints", Revision: 1})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	hints := func(fresh bool, grants ...d.Assignment) (whole, part []d.Permission) {
		t.Helper()
		whole, _, err := d.ContextHints(s, member, grants, now, fresh)
		if err != nil {
			t.Fatal(err)
		}
		if part, err = d.ScopedHints(s, member, grants, now, fresh); err != nil {
			t.Fatal(err)
		}
		for _, p := range part {
			if slices.Contains(whole, p) {
				t.Error("whole and partial at once", p)
			}
		}
		return whole, part
	}
	unitGrant, orgGrant := grant(d.Supervisor, d.UnitScope, unit), grant(d.Supervisor, d.OrgScope, s.OrgID().String())
	if whole, part := hints(false, unitGrant); len(whole) != 0 || !slices.Contains(part, d.Permission("fleet.asset.read")) || !slices.Contains(part, d.Permission("trip.trip.review")) || slices.Contains(part, d.Permission("fleet.asset.assign")) {
		t.Error("a supervisor of one unit", whole, part)
	}
	if _, part := hints(true, unitGrant); !slices.Contains(part, d.Permission("fleet.asset.assign")) || slices.Contains(part, d.Permission("exp.expense.review")) {
		t.Error("fresh proof adds exactly the role's write controls", part)
	}
	if whole, part := hints(true, unitGrant, orgGrant); len(part) != 0 || !slices.Contains(whole, d.Permission("trip.trip.review")) {
		t.Error("an organization-wide grant makes the permission whole", whole, part)
	}
	if _, part := hints(true, grant(d.Finance, d.UnitScope, unit), grant(d.Supervisor, d.OrgScope, s.OrgID().String())); !slices.Contains(part, d.Permission("exp.expense.review")) || slices.Contains(part, d.Permission("trip.trip.review")) {
		t.Error("each permission is whole or partial by itself", part)
	}
	if _, part := hints(true, grant(d.Driver, d.SelfScope, member)); len(part) != 0 {
		t.Error("own records are no partial permission", part)
	}
	if _, err := d.ScopedHints(s, "x", nil, now, true); err == nil {
		t.Error("an invalid member was accepted")
	}
}
