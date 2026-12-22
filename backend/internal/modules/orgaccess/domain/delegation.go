package domain

import (
	"errors"
	"slices"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

var (
	ErrDelegationInvalid  = errors.New("orgaccess: invalid delegation")
	ErrDelegationExceeds  = errors.New("orgaccess: delegation exceeds the delegator")
	ErrDelegationSelf     = errors.New("orgaccess: cannot delegate to oneself")
	ErrDelegationTooLong  = errors.New("orgaccess: delegation is longer than allowed")
	ErrDelegationNotFound = errors.New("orgaccess: delegation not found")
	ErrDelegationConflict = errors.New("orgaccess: delegation conflict")
)

// MaximumDelegationDays is the hard limit of BR-AUTH-008; the company settings
// may lower it and never raise it.
const MaximumDelegationDays = 180

// DelegationOrigin is the assignment a delegated grant comes from. Its zero
// value means that the member holds the grant as their own.
type DelegationOrigin struct {
	privateAssignment
	ID, DelegatorID string
	Role            Role
	Scope           ScopeType
	TargetID        string
}

// delegablePermissions is the closed list of rights that may pass by
// delegation (B-BR-EMP-721). Everything else stays with its holder: a key
// that is not here never passes, and a test forces a decision for each one.
var delegablePermissions = map[Permission]struct{}{
	"org.settings.read": {}, "idn.employee.read": {},
	"fleet.asset.read": {}, "fleet.asset.manage": {}, "fleet.asset.assign": {}, "fleet.reservation.manage": {}, "fleet.supplier.manage": {},
	"meter.reading.correct": {},
	"trip.mission.manage":   {}, "trip.trip.read": {}, "trip.trip.close_for_other": {}, "trip.trip.review": {},
	"check.template.manage": {}, "check.incident.manage": {}, "route.plan.manage": {},
	"gps.location.read_live": {}, "gps.track.read": {}, "gps.geofence.manage": {},
	"fuel.fueling.read": {}, "fuel.fueling.review": {}, "fuel.fueling.amend": {},
	"doc.document.read": {}, "doc.document.view_content": {}, "doc.document.confer": {}, "doc.document.allocate": {},
	"exp.expense.read": {}, "exp.expense.review": {}, "exp.category.manage": {},
	"budg.budget.read": {}, "budg.budget.manage": {}, "fin.payable.read": {}, "fin.payment.record": {}, "fin.period.close": {},
	"maint.workorder.manage": {}, "maint.workorder.review": {}, "maint.plan.manage": {},
	"stock.tank.manage": {}, "stock.movement.record": {}, "stock.reconcile": {},
	"kpi.dashboard.read": {}, "find.finding.read": {}, "find.finding.resolve": {},
	"agree.authorization.issue": {},
}

// Delegable reports whether a permission may pass by delegation at all.
func Delegable(permission Permission) bool {
	_, ok := delegablePermissions[permission]
	return ok
}

// recordDecisions are the delegable rights that decide something another person
// did or is owed. Their holder cannot decide their own record, so neither can
// who acts for them (B-BR-EMP-725).
var recordDecisions = map[Permission]struct{}{
	"trip.trip.review": {}, "trip.trip.close_for_other": {}, "fuel.fueling.review": {}, "fuel.fueling.amend": {}, "exp.expense.review": {},
	"meter.reading.correct": {}, "check.incident.manage": {}, "maint.workorder.review": {}, "find.finding.resolve": {}, "fin.payment.record": {},
}

// DecidesRecords reports a right under which the giver of a delegation must
// have no part in the record.
func DecidesRecords(permission Permission) bool {
	_, ok := recordDecisions[permission]
	return ok
}

// DelegableRoles are the roles a delegation may name.
func DelegableRoles() []Role { return []Role{FleetManager, Supervisor, Finance, Approver} }

// delegatedRule is what a delegated role gives for one permission: only the
// assigned-scope coverage of a delegable key that the source assignment's own
// role also has, with no restriction that the delegated rule would lose.
func delegatedRule(role Role, origin DelegationOrigin, permission Permission) (Rule, error) {
	catalog := SystemCatalog()
	rule, err := catalog.Lookup(role, permission)
	if err != nil {
		return Rule{}, err
	}
	source, err := catalog.Lookup(origin.Role, permission)
	if err != nil {
		return Rule{}, err
	}
	denied := Rule{role: role, permission: permission}
	if !Delegable(permission) || !slices.Contains(DelegableRoles(), role) || rule.Coverage() != AssignedScope || source.Coverage() != AssignedScope {
		return denied, nil
	}
	for _, requirement := range source.requirements {
		if !slices.Contains(rule.requirements, requirement) {
			return denied, nil
		}
	}
	return rule, nil
}

// Rule is the only way to ask what an assignment gives for a permission. An
// own assignment gives its role's catalog rule; a delegated one is bounded.
func (a Assignment) Rule(permission Permission) (Rule, error) {
	if a.Delegated() {
		return delegatedRule(a.value.Role, a.value.Delegation, permission)
	}
	return SystemCatalog().Lookup(a.value.Role, permission)
}

// Delegated reports a grant held only because another member passed it.
func (a Assignment) Delegated() bool { return a.value.Delegation != (DelegationOrigin{}) }

// OwnAssignments are the roles the member holds. Role management, invitations
// and ownership look only at these (B-BR-EMP-724).
func OwnAssignments(assignments []Assignment) []Assignment {
	if !slices.ContainsFunc(assignments, Assignment.Delegated) {
		return assignments
	}
	own := make([]Assignment, 0, len(assignments))
	for _, a := range assignments {
		if !a.Delegated() {
			own = append(own, a)
		}
	}
	return own
}

// WithinDelegation reports whether a role over a scope is contained in one
// source assignment: every right the delegation would pass is one the source
// role has, and the scope is the same or narrower.
func WithinDelegation(source DelegationOrigin, role Role, scope ScopeType, target string) bool {
	if !slices.Contains(DelegableRoles(), role) || source.Scope == SelfScope || scope == SelfScope || !ScopeWithin(source.Scope, source.TargetID, scope, target) {
		return false
	}
	catalog := SystemCatalog()
	for permission := range delegablePermissions {
		rule, err := catalog.Lookup(role, permission)
		if err != nil {
			return false
		}
		if rule.Coverage() != AssignedScope {
			continue
		}
		passed, err := delegatedRule(role, source, permission)
		if err != nil || passed.Coverage() != AssignedScope {
			return false
		}
	}
	return true
}

func validDelegated(v AssignmentSnapshot) bool {
	o := v.Delegation
	return canonicalID(o.ID) && canonicalID(o.DelegatorID) && canonicalID(o.TargetID) && o.ID == v.ID && o.DelegatorID == v.AssignedBy &&
		o.DelegatorID != v.MembershipID && !v.ValidTo.IsZero() && v.EndedAt.IsZero() && WithinDelegation(o, v.Role, v.Scope, v.TargetID)
}

// CoveringDelegations returns the delegations that cover the target when the
// member's own assignments do not: empty means that no delegation is used.
// The owning transaction records one of them and checks its giver
// (B-BR-EMP-725, 726). It grants nothing by itself.
func CoveringDelegations(scope kernel.OrgScope, member string, assignments []Assignment, permission Permission, target ResourceFacts, now time.Time) ([]DelegationOrigin, error) {
	own := OwnAssignments(assignments)
	if len(own) == len(assignments) {
		return nil, nil
	}
	_, err := CoveringRules(scope, member, own, permission, target, now)
	if err == nil {
		return nil, nil
	}
	if !errors.Is(err, ErrPermissionDenied) {
		return nil, err
	}
	var used []DelegationOrigin
	for _, a := range assignments {
		if !a.Delegated() {
			continue
		}
		if _, err := CoveringRules(scope, member, []Assignment{a}, permission, target, now); err == nil {
			used = append(used, a.value.Delegation)
		} else if !errors.Is(err, ErrPermissionDenied) {
			return nil, err
		}
	}
	return used, nil
}

// WholeCompany reports how a member holds a permission over every record of
// the company: by an own role, or only by these delegations. Neither means
// that the member reaches a part of it.
func WholeCompany(scope kernel.OrgScope, member string, assignments []Assignment, permission Permission, now time.Time) (bool, []DelegationOrigin, error) {
	target := ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
	_, err := CoveringRules(scope, member, OwnAssignments(assignments), permission, target, now)
	if err == nil {
		return true, nil, nil
	}
	if !errors.Is(err, ErrPermissionDenied) {
		return false, nil, err
	}
	by, err := CoveringDelegations(scope, member, assignments, permission, target, now)
	return false, by, err
}

// DelegationPeriod checks one requested period against the server clock and
// the company's limit. The end is required; days are of 24 hours.
func DelegationPeriod(from, to, now time.Time, maximumDays int) error {
	if from.IsZero() || to.IsZero() || now.IsZero() || !from.Before(to) || !to.After(now) || maximumDays < 1 {
		return ErrDelegationInvalid
	}
	if to.Sub(from) > time.Duration(min(maximumDays, MaximumDelegationDays))*24*time.Hour {
		return ErrDelegationTooLong
	}
	return nil
}
