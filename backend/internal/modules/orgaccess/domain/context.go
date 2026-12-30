package domain

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"time"
)

// ContextGrant and ContextHints describe current controls, not authorization.
// Every owning command independently repeats its proof and current source gates.
type ContextGrant struct {
	Role  Role      `json:"role"`
	Scope ScopeType `json:"scope"`
}

// scopedHints are the permissions whose lists and records follow a structural
// grant (B-BR-EMP-701); true marks a write control, shown with fresh proof only.
var scopedHints = []struct {
	permission Permission
	write      bool
}{
	{"fleet.asset.read", false}, {"fleet.asset.manage", true}, {"fleet.asset.assign", true}, {"fleet.reservation.manage", true}, {"meter.reading.correct", true},
	{"trip.mission.manage", false}, {"trip.trip.read", false}, {"trip.trip.review", false}, {"trip.trip.close_for_other", false},
	{"fuel.fueling.review", false}, {"exp.expense.review", false}, {"check.incident.manage", false}, {"auth.delegation.manage", true},
}

// ScopedHints returns the permissions the member currently holds only over a
// unit, cost centre, team or asset. A permission held organization-wide is in
// ContextHints instead, never in both.
func ScopedHints(scope kernel.OrgScope, member string, assignments []Assignment, now time.Time, fresh bool) ([]Permission, error) {
	hints := make([]Permission, 0)
	if scope.Validate() != nil || !canonicalID(member) || now.IsZero() {
		return nil, ErrAssignmentInvalid
	}
	facts := ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String(), Collection: true}
	for _, hint := range scopedHints {
		if hint.write && !fresh {
			continue
		}
		if reach, err := CollectionReach(scope, member, assignments, hint.permission, facts, now); err == nil && !reach.All {
			hints = append(hints, hint.permission)
		}
	}
	return hints, nil
}

// CanPrepareFiscalDraft returns the separate fresh-proof write hint for B-BR-FIS-278.
func CanPrepareFiscalDraft(scope kernel.OrgScope, member string, assignments []Assignment, now time.Time, fresh bool) bool {
	if !fresh || scope.Validate() != nil || !canonicalID(member) || now.IsZero() {
		return false
	}
	facts := ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	_, err := CoveringRules(scope, member, assignments, "fiscal.document.prepare", facts, now)
	return err == nil
}

func ContextHints(scope kernel.OrgScope, member string, assignments []Assignment, now time.Time, fresh bool) ([]Permission, []ContextGrant, error) {
	permissions := make([]Permission, 0, 4)
	grants := make([]ContextGrant, 0)
	if scope.Validate() != nil || now.IsZero() {
		return nil, nil, ErrAssignmentInvalid
	}
	if _, e := kernel.ParseOrgID(member); e != nil {
		return nil, nil, ErrAssignmentInvalid
	}
	facts := ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	// find.finding.resolve and org.group.manage gate only fresh-proof routes
	// (the consolidation list included), so they follow the write controls.
	for _, permission := range []Permission{"idn.employee.read", "idn.employee.manage", "idn.invitation.manage", "subs.plan.manage",
		"find.finding.resolve", "org.group.manage", "org.lifecycle.manage", "org.ownership.transfer", "fleet.asset.manage", "fleet.asset.assign", "fleet.reservation.manage", "meter.reading.correct", "auth.role.assign", "auth.delegation.manage", "idn.membership.manage", "rpt.export.run", "import.batch.run", "fin.period.reopen"} {
		if permission != "idn.employee.read" && !fresh {
			continue
		}
		target := facts
		if permission == "auth.role.assign" {
			// Match the role list's non-owner selector. Commands still
			// enforce the requested role and prevent privilege escalation.
			target.RequestedRole = Admin
		}
		if _, e := CoveringRules(scope, member, assignments, permission, target, now); e == nil {
			permissions = append(permissions, permission)
		}
	}
	// Reads remain visible with the current organization-wide assignment
	// even when the company cannot perform an ordinary write. The management,
	// stock, tracking and route codes also gate their own organization-wide
	// read routes without fresh proof; their commands still require it there.
	for _, permission := range []Permission{"doc.document.view_content", "subs.plan.read", "data.usage.read", "fleet.asset.read",
		"kpi.dashboard.read", "find.finding.read", "audit.event.read", "maint.plan.manage", "maint.workorder.manage", "fiscal.ledger.manage", "fiscal.ledger.read", "fiscal.document.read", "fiscal.document.approve", "fiscal.document.export", "stock.tank.manage", "stock.movement.record",
		"gps.location.read_live", "gps.track.read", "gps.geofence.manage", "route.plan.manage",
		"org.structure.manage", "org.legal_entity.manage", "org.settings.manage", "trip.mission.manage", "trip.trip.review", "fuel.fueling.review", "exp.expense.review",
		"check.template.manage", "check.incident.manage", "trip.trip.read", "fuel.fueling.read", "integ.connection.manage", "budg.budget.manage", "fleet.supplier.manage", "fin.period.close", "fin.payment.record", "maint.workorder.review", "back.support.approve", "trip.trip.close_for_other", "org.settings.read"} {
		if _, e := CoveringRules(scope, member, assignments, permission, facts, now); e == nil {
			permissions = append(permissions, permission)
		}
	}
	// A member may read only their own submissions through the SELF selector.
	own := ResourceFacts{OrgID: scope.OrgID(), ID: member, AssignedTo: member}
	if _, e := CoveringRules(scope, member, assignments, "exp.expense.read", own, now); e == nil {
		permissions = append(permissions, "exp.expense.read")
	}
	// Agreement routes resolve the organization as the fleet party of a
	// station agreement; the hint uses the same facts.
	fleetSide := ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String(), AgreementSide: FleetParty}
	for _, permission := range []Permission{"agree.agreement.manage", "agree.authorization.issue"} {
		if _, e := CoveringRules(scope, member, assignments, permission, fleetSide, now); e == nil {
			permissions = append(permissions, permission)
		}
	}
	if !fresh {
		return permissions, grants, nil
	}
	canInvite := false
	for _, p := range permissions {
		if p == "idn.invitation.manage" {
			canInvite = true
		}
	}
	if !canInvite {
		return permissions, grants, nil
	}
	// Only roles the member holds can be given: a received one never can.
	roles := make([]Role, 0, len(assignments))
	for _, a := range OwnAssignments(assignments) {
		v, e := a.Snapshot(scope)
		if e != nil {
			return nil, nil, e
		}
		valid, e := a.ValidAt(scope, now)
		if e != nil {
			return nil, nil, e
		}
		if valid && v.MembershipID == member && v.Scope == OrgScope {
			roles = append(roles, v.Role)
		}
	}
	for _, info := range SystemCatalog().Roles() {
		for _, kind := range []ScopeType{OrgScope, SelfScope} {
			if CanAssignScopedRole(SystemCatalog(), roles, info.Key, kind) {
				grants = append(grants, ContextGrant{Role: info.Key, Scope: kind})
			}
		}
	}
	return permissions, grants, nil
}
