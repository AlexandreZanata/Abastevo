package domain_test

import (
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"slices"
	"testing"
	"time"
)

func TestContextHintsRetainCurrentScopeFreshnessAndGrantContainment(t *testing.T) {
	s := assignmentScope(t, "7b0e2a54-0000-4000-8000-000000000301")
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	member := "7b0e2a54-0000-4000-8000-000000000601"
	role := func(kind d.Role, scope d.ScopeType, until time.Time) d.Assignment {
		target := s.OrgID().String()
		if scope == d.SelfScope {
			target = member
		}
		a, e := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: "7b0e2a54-0000-4000-8000-000000000701", MembershipID: member, AssignedBy: member, Role: kind, Scope: scope, TargetID: target, ValidFrom: now.Add(-time.Hour), ValidTo: until, Revision: 1, Reason: "synthetic context"})
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	owner := []d.Assignment{role(d.Owner, d.OrgScope, time.Time{})}
	p, g, e := d.ContextHints(s, member, owner, now, true)
	if e != nil || !slices.Contains(p, d.Permission("idn.employee.read")) || !slices.Contains(p, d.Permission("idn.invitation.manage")) || !slices.Contains(p, d.Permission("subs.plan.manage")) || !slices.Contains(p, d.Permission("fleet.asset.read")) || !slices.Contains(g, d.ContextGrant{Role: d.Owner, Scope: d.OrgScope}) {
		t.Fatal("current owner hints", p, g, e)
	}
	if !d.CanPrepareFiscalDraft(s, member, owner, now, true) || slices.Contains(p, d.Permission("fiscal.document.prepare")) {
		t.Fatal("a fresh organization owner cannot prepare the draft")
	}
	p, g, e = d.ContextHints(s, member, owner, now, false)
	if e != nil || !slices.Contains(p, d.Permission("idn.employee.read")) || !slices.Contains(p, d.Permission("subs.plan.read")) || !slices.Contains(p, d.Permission("fleet.asset.read")) || slices.Contains(p, d.Permission("subs.plan.manage")) || slices.Contains(p, d.Permission("idn.employee.manage")) || slices.Contains(p, d.Permission("idn.invitation.manage")) || len(g) != 0 {
		t.Fatal("stale proof granted sensitive controls", p, g, e)
	}
	if d.CanPrepareFiscalDraft(s, member, owner, now, false) || slices.Contains(p, d.Permission("fiscal.document.prepare")) {
		t.Fatal("stale proof offered draft preparation")
	}
	for _, assignments := range [][]d.Assignment{{role(d.Owner, d.OrgScope, now)}, {role(d.Admin, d.SelfScope, time.Time{})}, {role(d.Driver, d.SelfScope, time.Time{})}} {
		p, g, e = d.ContextHints(s, member, assignments, now, true)
		if e != nil || len(g) != 0 || d.CanPrepareFiscalDraft(s, member, assignments, now, true) || slices.Contains(p, d.Permission("fiscal.document.prepare")) || slices.Contains(p, d.Permission("subs.plan.read")) || slices.Contains(p, d.Permission("subs.plan.manage")) || slices.Contains(p, d.Permission("fleet.asset.read")) || slices.Contains(p, d.Permission("idn.employee.manage")) || slices.Contains(p, d.Permission("idn.invitation.manage")) {
			t.Fatal("invalid scope or period granted controls", p, g, e)
		}
	}
	_, g, e = d.ContextHints(s, member, []d.Assignment{role(d.Admin, d.OrgScope, time.Time{})}, now, true)
	if e != nil {
		t.Fatal(e)
	}
	for _, grant := range g {
		if grant.Role == d.Owner || !d.CanAssignScopedRole(d.SystemCatalog(), []d.Role{d.Admin}, grant.Role, grant.Scope) {
			t.Fatal("grant escalation", grant)
		}
	}
}

// EMP-CHECK-004 (B-BR-EMP-507, EDR-329): the document-content hint appears
// only when a current ORG assignment covers doc.document.view_content on the
// organization, whatever the proof freshness; structural, SELF, expired and
// keyless roles give none. The hint is a read hint, never a write control.
func TestContextHintsOfferDocumentContentOnlyWithOrganizationCoverage(t *testing.T) {
	s := assignmentScope(t, "7b0e2a54-0000-4000-8000-000000000302")
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	member := "7b0e2a54-0000-4000-8000-000000000602"
	unit := "7b0e2a54-0000-4000-8000-000000000802"
	role := func(kind d.Role, scope d.ScopeType, until time.Time) d.Assignment {
		target := s.OrgID().String()
		switch scope {
		case d.SelfScope:
			target = member
		case d.UnitScope:
			target = unit
		}
		a, e := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: "7b0e2a54-0000-4000-8000-000000000702", MembershipID: member, AssignedBy: member, Role: kind, Scope: scope, TargetID: target, ValidFrom: now.Add(-time.Hour), ValidTo: until, Revision: 1, Reason: "synthetic content hint"})
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	const content = d.Permission("doc.document.view_content")
	for name, a := range map[string]d.Assignment{"owner": role(d.Owner, d.OrgScope, time.Time{}), "fleet manager": role(d.FleetManager, d.OrgScope, time.Time{}),
		"finance": role(d.Finance, d.OrgScope, time.Time{}), "approver": role(d.Approver, d.OrgScope, time.Time{})} {
		for _, fresh := range []bool{true, false} {
			p, _, e := d.ContextHints(s, member, []d.Assignment{a}, now, fresh)
			if e != nil || !slices.Contains(p, content) {
				t.Fatal("ORG content holder without the hint", name, fresh, p, e)
			}
			if !fresh && (slices.Contains(p, d.Permission("idn.employee.manage")) || slices.Contains(p, d.Permission("idn.invitation.manage"))) {
				t.Fatal("the content hint opened a write control", name, p)
			}
		}
	}
	for name, a := range map[string]d.Assignment{"supervisor": role(d.Supervisor, d.OrgScope, time.Time{}), "unit fleet manager": role(d.FleetManager, d.UnitScope, time.Time{}),
		"auditor": role(d.Auditor, d.OrgScope, time.Time{}), "self driver": role(d.Driver, d.SelfScope, time.Time{}), "expired owner": role(d.Owner, d.OrgScope, now)} {
		p, _, e := d.ContextHints(s, member, []d.Assignment{a}, now, true)
		if e != nil || slices.Contains(p, content) {
			t.Fatal("content hint without ORG coverage", name, p, e)
		}
	}
	if p, _, e := d.ContextHints(s, member, nil, now, true); e != nil || len(p) != 0 {
		t.Fatal("hints without any assignment", p, e)
	}
}

// The company web gates its management, operations and agreements panels on
// the codes their server routes check. Each hint follows the role matrix for
// a current ORG assignment on the organization root (agreements as the fleet
// party); the fresh-only codes need fresh, writable proof; a driver, a SELF or
// UNIT assignment and an expired role get none. Hints never grant.
func TestContextHintsFollowManagementOperationsAndAgreementRoutes(t *testing.T) {
	s := assignmentScope(t, "7b0e2a54-0000-4000-8000-000000000303")
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	member := "7b0e2a54-0000-4000-8000-000000000603"
	unit := "7b0e2a54-0000-4000-8000-000000000803"
	role := func(kind d.Role, scope d.ScopeType, until time.Time) d.Assignment {
		target := s.OrgID().String()
		switch scope {
		case d.SelfScope:
			target = member
		case d.UnitScope:
			target = unit
		}
		a, e := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: "7b0e2a54-0000-4000-8000-000000000703", MembershipID: member, AssignedBy: member, Role: kind, Scope: scope, TargetID: target, ValidFrom: now.Add(-time.Hour), ValidTo: until, Revision: 1, Reason: "synthetic panel hint"})
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	vocabulary := []d.Permission{"kpi.dashboard.read", "find.finding.read", "find.finding.resolve", "audit.event.read", "maint.plan.manage", "maint.workorder.manage",
		"stock.tank.manage", "stock.movement.record", "org.group.manage", "gps.location.read_live", "gps.track.read", "gps.geofence.manage", "route.plan.manage",
		"agree.agreement.manage", "agree.authorization.issue",
		"trip.mission.manage", "trip.trip.review", "fuel.fueling.review", "meter.reading.correct", "fleet.asset.manage", "fleet.asset.assign",
		"org.structure.manage", "auth.role.assign", "idn.membership.manage", "exp.expense.review", "check.template.manage", "check.incident.manage", "trip.trip.read", "fuel.fueling.read", "rpt.export.run", "import.batch.run", "integ.connection.manage", "budg.budget.manage", "fin.period.close", "fin.period.reopen", "maint.workorder.review", "back.support.approve", "trip.trip.close_for_other", "org.settings.read"}
	freshOnly := []d.Permission{"find.finding.resolve", "org.group.manage", "meter.reading.correct", "fleet.asset.manage", "fleet.asset.assign", "auth.role.assign", "idn.membership.manage", "rpt.export.run", "import.batch.run", "fin.period.reopen"}
	manager := []d.Permission{"kpi.dashboard.read", "find.finding.read", "find.finding.resolve", "maint.plan.manage", "maint.workorder.manage", "stock.tank.manage",
		"stock.movement.record", "gps.location.read_live", "gps.track.read", "gps.geofence.manage", "route.plan.manage", "agree.agreement.manage", "agree.authorization.issue",
		"trip.mission.manage", "trip.trip.review", "fuel.fueling.review", "meter.reading.correct", "fleet.asset.manage", "fleet.asset.assign", "check.template.manage", "check.incident.manage", "trip.trip.read", "fuel.fueling.read", "rpt.export.run", "import.batch.run", "trip.trip.close_for_other", "org.settings.read"}
	for name, tc := range map[string]struct {
		assignment d.Assignment
		want       []d.Permission
	}{
		"owner":         {role(d.Owner, d.OrgScope, time.Time{}), vocabulary},
		"admin":         {role(d.Admin, d.OrgScope, time.Time{}), append(slices.Clone(manager), "audit.event.read", "org.structure.manage", "auth.role.assign", "idn.membership.manage", "exp.expense.review", "integ.connection.manage", "budg.budget.manage", "maint.workorder.review", "back.support.approve")},
		"fleet manager": {role(d.FleetManager, d.OrgScope, time.Time{}), manager},
		"supervisor":    {role(d.Supervisor, d.OrgScope, time.Time{}), []d.Permission{"kpi.dashboard.read", "gps.location.read_live", "gps.track.read", "route.plan.manage", "agree.authorization.issue", "trip.mission.manage", "trip.trip.review", "meter.reading.correct", "fleet.asset.assign", "check.incident.manage", "trip.trip.read", "fuel.fueling.read", "trip.trip.close_for_other", "org.settings.read"}},
		"finance":       {role(d.Finance, d.OrgScope, time.Time{}), []d.Permission{"kpi.dashboard.read", "find.finding.read", "find.finding.resolve", "agree.agreement.manage", "fuel.fueling.review", "exp.expense.review", "trip.trip.read", "fuel.fueling.read", "rpt.export.run", "import.batch.run", "budg.budget.manage", "maint.workorder.review", "fin.period.close", "fin.period.reopen", "org.settings.read"}},
		"operations":    {role(d.OperationsStaff, d.OrgScope, time.Time{}), []d.Permission{"stock.movement.record"}},
		// EDR-455: the auditor's panel is the audit trail and nothing else.
		"auditor":            {role(d.Auditor, d.OrgScope, time.Time{}), []d.Permission{"audit.event.read"}},
		"unit auditor":       {role(d.Auditor, d.UnitScope, time.Time{}), nil},
		"approver":           {role(d.Approver, d.OrgScope, time.Time{}), []d.Permission{"trip.trip.review", "fuel.fueling.review", "exp.expense.review", "trip.trip.read", "fuel.fueling.read", "maint.workorder.review", "org.settings.read"}},
		"org driver":         {role(d.Driver, d.OrgScope, time.Time{}), nil},
		"self driver":        {role(d.Driver, d.SelfScope, time.Time{}), nil},
		"self admin":         {role(d.Admin, d.SelfScope, time.Time{}), nil},
		"unit admin":         {role(d.Admin, d.UnitScope, time.Time{}), nil},
		"unit fleet manager": {role(d.FleetManager, d.UnitScope, time.Time{}), nil},
		"expired owner":      {role(d.Owner, d.OrgScope, now), nil},
	} {
		for _, fresh := range []bool{true, false} {
			p, _, e := d.ContextHints(s, member, []d.Assignment{tc.assignment}, now, fresh)
			if e != nil {
				t.Fatal(name, e)
			}
			for _, permission := range vocabulary {
				want := slices.Contains(tc.want, permission) && (fresh || !slices.Contains(freshOnly, permission))
				if slices.Contains(p, permission) != want {
					t.Fatal("panel hint mismatch", name, fresh, permission, p)
				}
			}
			if name == "self driver" && !slices.Contains(p, d.Permission("exp.expense.read")) {
				t.Fatal("driver lacks their own expense read")
			}
			if len(p) != len(slices.Compact(slices.Sorted(slices.Values(p)))) {
				t.Fatal("duplicated hint", name, p)
			}
		}
	}
}

// B-BR-EMP-655: the panel offers a screen only from a hint, so every command it
// can send has one. Commands follow the proof freshness; the settings and legal
// entity routes also serve reads, so their hints stay without it.
func TestContextHintsOfferEveryPanelCommand(t *testing.T) {
	s := assignmentScope(t, "7b0e2a54-0000-4000-8000-000000000303")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	member := "7b0e2a54-0000-4000-8000-000000000603"
	role := func(kind d.Role) []d.Assignment {
		a, e := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: "7b0e2a54-0000-4000-8000-000000000703", MembershipID: member, AssignedBy: member, Role: kind, Scope: d.OrgScope, TargetID: s.OrgID().String(), ValidFrom: now.Add(-time.Hour), Revision: 1, Reason: "synthetic context"})
		if e != nil {
			t.Fatal(e)
		}
		return []d.Assignment{a}
	}
	// Every hint of an auditor, not only the known vocabulary above.
	for _, fresh := range []bool{true, false} {
		if got, scoped, e := d.ContextHints(s, member, role(d.Auditor), now, fresh); e != nil || !slices.Equal(got, []d.Permission{"audit.event.read"}) || len(scoped) != 0 {
			t.Fatal("auditor hints", fresh, got, scoped, e)
		}
	}
	commands := []d.Permission{"fleet.reservation.manage", "org.lifecycle.manage", "org.ownership.transfer"}
	reads := []d.Permission{"org.legal_entity.manage", "org.settings.manage"}
	for _, c := range []struct {
		role  d.Role
		fresh bool
		want  []d.Permission
	}{
		{d.Owner, true, append(slices.Clone(commands), reads...)},
		{d.Owner, false, reads},
		{d.FleetManager, true, commands[:1]},
		{d.Auditor, true, nil},
	} {
		got, _, e := d.ContextHints(s, member, role(c.role), now, c.fresh)
		if e != nil {
			t.Fatal(e)
		}
		for _, p := range append(slices.Clone(commands), reads...) {
			if slices.Contains(got, p) != slices.Contains(c.want, p) {
				t.Errorf("%s fresh=%v: hint %s = %v", c.role, c.fresh, p, slices.Contains(got, p))
			}
		}
	}
}
