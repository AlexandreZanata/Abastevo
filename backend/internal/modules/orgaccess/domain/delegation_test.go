package domain_test

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

const (
	delegationOrg   = "7b0e2a54-0000-4000-8000-000000000301"
	delegator       = "7b0e2a54-0000-4000-8000-000000000601"
	substitute      = "7b0e2a54-0000-4000-8000-000000000602"
	thirdMember     = "7b0e2a54-0000-4000-8000-000000000603"
	delegationID    = "7b0e2a54-0000-4000-8000-000000000801"
	delegatedRecord = "7b0e2a54-0000-4000-8000-000000000901"
	northUnit       = "7b0e2a54-0000-4000-8000-0000000000a1"
	southUnit       = "7b0e2a54-0000-4000-8000-0000000000a2"
)

var delegationNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func delegated(role d.Role, scope d.ScopeType, target string, source d.Role, sourceScope d.ScopeType, sourceTarget string) d.AssignmentSnapshot {
	return d.AssignmentSnapshot{ID: delegationID, MembershipID: substitute, AssignedBy: delegator, Role: role, Scope: scope, TargetID: target,
		ValidFrom: delegationNow.Add(-time.Hour), ValidTo: delegationNow.Add(time.Hour), Reason: "synthetic holiday", Revision: 1,
		Delegation: d.DelegationOrigin{ID: delegationID, DelegatorID: delegator, Role: source, Scope: sourceScope, TargetID: sourceTarget}}
}

// B-BR-EMP-721: every key of the catalog is decided here, independently of the
// source list. A new key fails this test until somebody decides it.
func TestEveryPermissionIsDecidedForDelegation(t *testing.T) {
	passes := strings.Fields(`org.settings.read idn.employee.read
 fleet.asset.read fleet.asset.manage fleet.asset.assign fleet.reservation.manage fleet.supplier.manage meter.reading.correct
 trip.mission.manage trip.trip.read trip.trip.close_for_other trip.trip.review check.template.manage check.incident.manage
 route.plan.manage gps.location.read_live gps.track.read gps.geofence.manage fuel.fueling.read fuel.fueling.review fuel.fueling.amend
 doc.document.read doc.document.view_content doc.document.confer doc.document.allocate exp.expense.read exp.expense.review exp.category.manage
 budg.budget.read budg.budget.manage fin.payable.read fin.payment.record fin.period.close maint.workorder.manage maint.workorder.review maint.plan.manage
 stock.tank.manage stock.movement.record stock.reconcile kpi.dashboard.read find.finding.read find.finding.resolve agree.authorization.issue`)
	stays := strings.Fields(`fiscal.ledger.manage fiscal.ledger.read fiscal.document.read fiscal.document.prepare fiscal.document.approve
 fiscal.document.issue fiscal.document.cancel fiscal.document.export org.settings.manage org.structure.manage org.legal_entity.manage org.ownership.transfer org.ownership.respond org.lifecycle.manage org.group.manage
 idn.employee.manage idn.invitation.manage idn.credential.manage idn.membership.manage auth.role.read auth.role.assign auth.delegation.manage
 meter.reading.record trip.trip.start check.checklist.execute check.incident.report fuel.fueling.record doc.document.attach exp.expense.record maint.request.create
 appr.policy.manage fin.period.reopen rpt.export.run audit.event.read import.batch.run notif.rule.manage integ.connection.manage subs.plan.read subs.plan.manage
 data.key.manage data.usage.read claim.claim.submit stn.team.manage stn.profile.edit stn.price.publish stn.reply.official stn.metrics.read
 agree.agreement.manage agree.redemption.confirm back.support.approve`)
	decided := map[d.Permission]bool{}
	for value, keys := range map[bool][]string{true: passes, false: stays} {
		for _, key := range keys {
			if _, twice := decided[d.Permission(key)]; twice {
				t.Errorf("%s decided twice", key)
			}
			decided[d.Permission(key)] = value
		}
	}
	registry := d.SystemCatalog().Permissions()
	if len(decided) != len(registry) {
		t.Errorf("decided %d of %d permissions", len(decided), len(registry))
	}
	for _, permission := range registry {
		want, ok := decided[permission]
		if !ok || d.Delegable(permission) != want {
			t.Errorf("%s: delegable=%v, decided=%v %v", permission, d.Delegable(permission), want, ok)
		}
	}
	if d.Delegable("unknown.key") {
		t.Error("an unknown key passes")
	}
}

// B-BR-EMP-720: exactly these roles are contained in these ones.
func TestDelegatedRolesAreContainedInTheSource(t *testing.T) {
	want := map[d.Role][]d.Role{
		d.Owner:        {d.FleetManager, d.Supervisor, d.Finance, d.Approver},
		d.Admin:        {d.FleetManager, d.Supervisor, d.Approver},
		d.FleetManager: {d.FleetManager, d.Supervisor},
		d.Supervisor:   {d.Supervisor},
		d.Finance:      {d.Finance},
		d.Approver:     {d.Approver},
	}
	for _, source := range d.SystemCatalog().Roles() {
		var got []d.Role
		for _, role := range d.SystemCatalog().Roles() {
			if d.WithinDelegation(d.DelegationOrigin{Role: source.Key, Scope: d.OrgScope, TargetID: delegationOrg}, role.Key, d.OrgScope, delegationOrg) {
				got = append(got, role.Key)
			}
		}
		slices.Sort(got)
		expected := slices.Clone(want[source.Key])
		slices.Sort(expected)
		if !slices.Equal(got, expected) {
			t.Errorf("%s passes %v, want %v", source.Key, got, expected)
		}
	}
	for _, c := range []struct {
		name        string
		outer       d.ScopeType
		outerTarget string
		inner       d.ScopeType
		innerTarget string
		want        bool
	}{
		{"same unit", d.UnitScope, northUnit, d.UnitScope, northUnit, true},
		{"other unit", d.UnitScope, northUnit, d.UnitScope, southUnit, false},
		{"unit to company", d.UnitScope, northUnit, d.OrgScope, delegationOrg, false},
		{"company to unit", d.OrgScope, delegationOrg, d.UnitScope, southUnit, true},
		{"unit to asset", d.UnitScope, northUnit, d.AssetScope, southUnit, false},
		{"own records", d.OrgScope, delegationOrg, d.SelfScope, substitute, false},
		{"from own records", d.SelfScope, delegator, d.SelfScope, delegator, false},
		{"unknown scope", d.OrgScope, delegationOrg, "STATION", southUnit, false},
	} {
		if got := d.WithinDelegation(d.DelegationOrigin{Role: d.FleetManager, Scope: c.outer, TargetID: c.outerTarget}, d.Supervisor, c.inner, c.innerTarget); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// B-BR-EMP-723, 724: over every role, scope, permission and record, what a
// delegation covers is something its giver covers too, and is delegable.
func TestDelegationNeverCoversMoreThanItsSource(t *testing.T) {
	s := assignmentScope(t, delegationOrg)
	facts := func(change func(*d.ResourceFacts)) d.ResourceFacts {
		f := d.ResourceFacts{OrgID: s.OrgID(), ID: delegatedRecord}
		change(&f)
		return f
	}
	targets := []d.ResourceFacts{
		facts(func(*d.ResourceFacts) {}),
		facts(func(f *d.ResourceFacts) { f.UnitID = northUnit }),
		facts(func(f *d.ResourceFacts) { f.UnitID = southUnit }),
		facts(func(f *d.ResourceFacts) { f.AuthoredBy, f.TripDriver, f.UnitID = substitute, substitute, northUnit }),
		facts(func(f *d.ResourceFacts) { f.AuthoredBy, f.TripDriver = substitute, substitute }),
		facts(func(f *d.ResourceFacts) { f.AssignedTo = substitute }),
		facts(func(f *d.ResourceFacts) { f.AgreementSide = d.FleetParty }),
		facts(func(f *d.ResourceFacts) { f.RecordedTrack, f.UnitID = true, northUnit }),
		facts(func(f *d.ResourceFacts) { f.RequestedRole = d.Finance }),
		{OrgID: s.OrgID(), ID: delegationOrg, Collection: true},
	}
	scopes := map[d.ScopeType]string{d.OrgScope: delegationOrg, d.UnitScope: northUnit}
	covered := 0
	for _, source := range d.SystemCatalog().Roles() {
		for outer, outerTarget := range scopes {
			held, err := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: thirdMember, MembershipID: delegator, AssignedBy: thirdMember, Role: source.Key, Scope: outer, TargetID: outerTarget, ValidFrom: delegationNow.Add(-time.Hour), Reason: "synthetic", Revision: 1})
			if err != nil {
				continue
			}
			for _, role := range d.SystemCatalog().Roles() {
				for inner, innerTarget := range scopes {
					v := delegated(role.Key, inner, innerTarget, source.Key, outer, outerTarget)
					v.OrgID = s.OrgID()
					received, err := d.RehydrateAssignment(s, v)
					if within := d.WithinDelegation(v.Delegation, role.Key, inner, innerTarget); within != (err == nil) {
						t.Fatalf("%s to %s: contained=%v, %v", source.Key, role.Key, within, err)
					}
					if err != nil {
						continue
					}
					for _, permission := range d.SystemCatalog().Permissions() {
						for i, target := range targets {
							_, err := d.CoveringRules(s, substitute, []d.Assignment{received}, permission, target, delegationNow)
							if err != nil {
								continue
							}
							covered++
							if !d.Delegable(permission) {
								t.Fatalf("%s passes %s", role.Key, permission)
							}
							// The giver has no own record among these targets, so the giver
							// must cover it with the assignment alone.
							if _, err := d.CoveringRules(s, delegator, []d.Assignment{held}, permission, target, delegationNow); err != nil {
								t.Fatalf("%s/%s over target %d: the substitute covers what %s does not", role.Key, permission, i, source.Key)
							}
						}
					}
				}
			}
		}
	}
	if covered < 500 {
		t.Fatalf("only %d covered cells were compared", covered)
	}
}

func TestDelegatedAssignmentRefusesWhatItCannotProve(t *testing.T) {
	s := assignmentScope(t, delegationOrg)
	base := func() d.AssignmentSnapshot {
		v := delegated(d.Supervisor, d.UnitScope, northUnit, d.FleetManager, d.OrgScope, delegationOrg)
		v.OrgID = s.OrgID()
		return v
	}
	if _, err := d.RehydrateAssignment(s, base()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*d.AssignmentSnapshot){
		"no end":           func(v *d.AssignmentSnapshot) { v.ValidTo = time.Time{} },
		"ended":            func(v *d.AssignmentSnapshot) { v.EndedAt, v.Revision = delegationNow, 2 },
		"to oneself":       func(v *d.AssignmentSnapshot) { v.MembershipID = delegator },
		"another giver":    func(v *d.AssignmentSnapshot) { v.AssignedBy = thirdMember },
		"another identity": func(v *d.AssignmentSnapshot) { v.Delegation.ID = thirdMember },
		"no giver":         func(v *d.AssignmentSnapshot) { v.Delegation.DelegatorID = "" },
		"no identity":      func(v *d.AssignmentSnapshot) { v.Delegation.ID = "" },
		"owner": func(v *d.AssignmentSnapshot) {
			v.Role, v.Scope, v.TargetID, v.Delegation.Role = d.Owner, d.OrgScope, delegationOrg, d.Owner
		},
		"administrator":       func(v *d.AssignmentSnapshot) { v.Role, v.Delegation.Role = d.Admin, d.Admin },
		"driver":              func(v *d.AssignmentSnapshot) { v.Role, v.Delegation.Role = d.Driver, d.Driver },
		"auditor":             func(v *d.AssignmentSnapshot) { v.Role, v.Delegation.Role = d.Auditor, d.Auditor },
		"wider role":          func(v *d.AssignmentSnapshot) { v.Role, v.Delegation.Role = d.FleetManager, d.Supervisor },
		"payments from admin": func(v *d.AssignmentSnapshot) { v.Role, v.Delegation.Role = d.Finance, d.Admin },
		"wider scope":         func(v *d.AssignmentSnapshot) { v.Delegation.Scope, v.Delegation.TargetID = d.UnitScope, southUnit },
		"unknown source":      func(v *d.AssignmentSnapshot) { v.Delegation.Role = "ROOT" },
		"own records":         func(v *d.AssignmentSnapshot) { v.Scope, v.TargetID = d.SelfScope, substitute },
	} {
		v := base()
		change(&v)
		if _, err := d.RehydrateAssignment(s, v); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// B-BR-EMP-724: a received role is never a held one.
func TestReceivedRolesNeverManageRoles(t *testing.T) {
	s := assignmentScope(t, delegationOrg)
	own := func(role d.Role) d.Assignment {
		a, err := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: thirdMember, MembershipID: substitute, AssignedBy: delegator, Role: role, Scope: d.OrgScope, TargetID: delegationOrg, ValidFrom: delegationNow.Add(-time.Hour), Reason: "synthetic", Revision: 1})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	v := delegated(d.Finance, d.OrgScope, delegationOrg, d.Owner, d.OrgScope, delegationOrg)
	v.OrgID = s.OrgID()
	finance, err := d.RehydrateAssignment(s, v)
	if err != nil {
		t.Fatal(err)
	}
	admin := own(d.Admin)
	alone := []d.Assignment{admin}
	both := []d.Assignment{finance, admin}
	if !finance.Delegated() || admin.Delegated() || len(d.OwnAssignments(both)) != 1 || len(d.OwnAssignments([]d.Assignment{finance})) != 0 || len(d.OwnAssignments(alone)) != 1 {
		t.Fatal("own assignments are not separated")
	}
	permissionsBefore, before, err := d.ContextHints(s, substitute, alone, delegationNow, true)
	if err != nil {
		t.Fatal(err)
	}
	permissionsAfter, after, err := d.ContextHints(s, substitute, both, delegationNow, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) == 0 || !reflect.DeepEqual(before, after) {
		t.Errorf("invitation roles changed: %v, %v", before, after)
	}
	if !slices.Contains(permissionsAfter, "fin.payment.record") || slices.Contains(permissionsBefore, "fin.payment.record") {
		t.Error("the received right is not shown")
	}
	for _, permission := range []d.Permission{"fin.period.reopen", "auth.delegation.manage", "auth.role.assign", "rpt.export.run"} {
		if _, err := d.CoveringRules(s, substitute, []d.Assignment{finance}, permission, d.ResourceFacts{OrgID: s.OrgID(), ID: delegationOrg, RequestedRole: d.Finance}, delegationNow); !errors.Is(err, d.ErrPermissionDenied) {
			t.Errorf("%s: %v", permission, err)
		}
	}
}

// B-BR-EMP-726: a delegation is named only when own rights are not enough.
func TestCoveringDelegationsNamesOnlyWhatIsNeeded(t *testing.T) {
	s := assignmentScope(t, delegationOrg)
	received := func(id string, role d.Role, scope d.ScopeType, target string) d.Assignment {
		v := delegated(role, scope, target, d.Owner, d.OrgScope, delegationOrg)
		v.OrgID, v.ID, v.Delegation.ID = s.OrgID(), id, id
		a, err := d.RehydrateAssignment(s, v)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	own, err := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: thirdMember, MembershipID: substitute, AssignedBy: delegator, Role: d.Supervisor, Scope: d.UnitScope, TargetID: southUnit, ValidFrom: delegationNow.Add(-time.Hour), Reason: "synthetic", Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	const second = "7b0e2a54-0000-4000-8000-000000000802"
	all := []d.Assignment{received(delegationID, d.Supervisor, d.UnitScope, northUnit), received(second, d.Approver, d.OrgScope, delegationOrg), own}
	for _, c := range []struct {
		name       string
		permission d.Permission
		unit       string
		at         time.Time
		want       []string
	}{
		{"both cover", "trip.trip.review", northUnit, delegationNow, []string{delegationID, second}},
		{"own covers", "trip.trip.review", southUnit, delegationNow, nil},
		{"only one covers", "trip.mission.manage", northUnit, delegationNow, []string{delegationID}},
		{"none covers", "trip.mission.manage", "", delegationNow, nil},
		{"after the end", "trip.trip.review", northUnit, delegationNow.Add(time.Hour), nil},
		{"before the start", "trip.trip.review", northUnit, delegationNow.Add(-2 * time.Hour), nil},
	} {
		used, err := d.CoveringDelegations(s, substitute, all, c.permission, d.ResourceFacts{OrgID: s.OrgID(), ID: delegatedRecord, UnitID: c.unit}, c.at)
		if err != nil {
			t.Fatal(c.name, err)
		}
		var ids []string
		for _, origin := range used {
			if origin.DelegatorID != delegator {
				t.Errorf("%s: giver %s", c.name, origin.DelegatorID)
			}
			ids = append(ids, origin.ID)
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%s: %v, want %v", c.name, ids, c.want)
		}
	}
	if used, err := d.CoveringDelegations(s, substitute, []d.Assignment{own}, "trip.trip.review", d.ResourceFacts{OrgID: s.OrgID(), ID: delegatedRecord, UnitID: northUnit}, delegationNow); err != nil || used != nil {
		t.Fatal("a member without delegations is evaluated again", used, err)
	}
	// B-BR-EMP-747: only what reaches every record counts for the company.
	for name, c := range map[string]struct {
		held []d.Assignment
		own  bool
		by   int
	}{"a part": {[]d.Assignment{own}, false, 0}, "a part of each": {[]d.Assignment{all[0], own}, false, 0}, "received": {all, false, 1}, "nothing": {nil, false, 0}} {
		held, by, err := d.WholeCompany(s, substitute, c.held, "trip.trip.review", delegationNow)
		if err != nil || held != c.own || len(by) != c.by || c.by == 1 && by[0].ID != second {
			t.Errorf("%s: %v %v %v", name, held, by, err)
		}
	}
	whole, err := d.RehydrateAssignment(s, d.AssignmentSnapshot{OrgID: s.OrgID(), ID: delegatedRecord, MembershipID: substitute, AssignedBy: delegator, Role: d.Approver, Scope: d.OrgScope, TargetID: delegationOrg, ValidFrom: delegationNow.Add(-time.Hour), Reason: "synthetic", Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	if held, by, err := d.WholeCompany(s, substitute, append(slices.Clone(all), whole), "trip.trip.review", delegationNow); err != nil || !held || by != nil {
		t.Error("an own right names a delegation", held, by, err)
	}
}

func TestDelegationPeriodIsBounded(t *testing.T) {
	now := delegationNow
	day := 24 * time.Hour
	cases := map[string]struct {
		from, to time.Time
		maximum  int
		want     error
	}{
		"one hour":          {now, now.Add(time.Hour), 90, nil},
		"exact maximum":     {now, now.Add(90 * day), 90, nil},
		"one microsecond":   {now, now.Add(90*day + time.Microsecond), 90, d.ErrDelegationTooLong},
		"later start":       {now.Add(30 * day), now.Add(100 * day), 90, nil},
		"no end":            {now, time.Time{}, 90, d.ErrDelegationInvalid},
		"no start":          {time.Time{}, now.Add(day), 90, d.ErrDelegationInvalid},
		"start is end":      {now.Add(day), now.Add(day), 90, d.ErrDelegationInvalid},
		"start after end":   {now.Add(2 * day), now.Add(day), 90, d.ErrDelegationInvalid},
		"already over":      {now.Add(-2 * day), now.Add(-day), 90, d.ErrDelegationInvalid},
		"ends now":          {now.Add(-day), now, 90, d.ErrDelegationInvalid},
		"hard limit":        {now, now.Add(181 * day), 400, d.ErrDelegationTooLong},
		"setting of nought": {now, now.Add(day), 0, d.ErrDelegationInvalid},
	}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		c := cases[name]
		if err := d.DelegationPeriod(c.from, c.to, now, c.maximum); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
