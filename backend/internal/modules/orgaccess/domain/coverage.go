package domain

import (
	"errors"
	"slices"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

var (
	ErrPermissionDenied = errors.New("orgaccess: permission denied")
	ErrResourceNotFound = errors.New("orgaccess: resource not found")
)

// PermissionDenial exposes only a source-registered key, never a record ID.
type PermissionDenial struct{ permission Permission }

func (e *PermissionDenial) Error() string { return ErrPermissionDenied.Error() }
func (e *PermissionDenial) Unwrap() error { return ErrPermissionDenied }
func (e *PermissionDenial) Permission() Permission {
	if e == nil {
		return ""
	}
	return e.permission
}

// DenyPermission constructs a bounded denial for a registered source key.
func DenyPermission(permission Permission) error {
	if _, err := SystemCatalog().Lookup(Owner, permission); err != nil {
		return err
	}
	return &PermissionDenial{permission: permission}
}

type AgreementParty string

const (
	FleetParty   AgreementParty = "FLEET"
	StationParty AgreementParty = "STATION"
)

// ResourceFacts come from a scoped server-owned resource resolver, never the
// request body, selected client context or cached authority. The owning record
// policy still checks lifecycle, separation of duties and other record rules.
type ResourceFacts struct {
	privateAssignment
	OrgID                                  kernel.OrgID
	ID, AuthoredBy, AssignedTo, TripDriver string
	AgreementSide                          AgreementParty
	RecordedTrack, StationAuthorityLive    bool
	RequestedRole                          Role
	// Structural snapshot (BR-AUTH-004/005), set only by a server structure
	// source: the unit, cost centre and asset the record stored at creation
	// (an asset itself: its allocation at the evaluated instant) and the teams
	// whose links covered the record's author or assignee at its stored
	// instant. Empty means "none"; nothing is derived from another field.
	UnitID, CostCentreID, AssetID string
	Teams                         []string
	// Collection states that the target is one organization-level list whose
	// owner filters every row by the member's Reach (B-BR-EMP-700). Only a
	// source-owned list resolver and the owning transaction set it, never a
	// request: without both a structural grant opens no list.
	Collection bool
}

// WithStructure returns these facts with only the structural fields taken
// from resolved, after proving that resolved describes the same record.
func (r ResourceFacts) WithStructure(scope kernel.OrgScope, resolved ResourceFacts) (ResourceFacts, error) {
	if err := r.Validate(scope); err != nil {
		return ResourceFacts{}, err
	}
	if err := resolved.Validate(scope); err != nil {
		return ResourceFacts{}, err
	}
	if resolved.OrgID != r.OrgID || resolved.ID != r.ID || resolved.AuthoredBy != r.AuthoredBy || resolved.AssignedTo != r.AssignedTo || resolved.TripDriver != r.TripDriver || resolved.AgreementSide != r.AgreementSide || resolved.RecordedTrack != r.RecordedTrack || resolved.StationAuthorityLive != r.StationAuthorityLive || resolved.RequestedRole != r.RequestedRole || resolved.Collection != r.Collection {
		return ResourceFacts{}, ErrAssignmentInvalid
	}
	r.UnitID, r.CostCentreID, r.AssetID, r.Teams = resolved.UnitID, resolved.CostCentreID, resolved.AssetID, slices.Clone(resolved.Teams)
	return r, nil
}

// StructuralCandidate reports whether the member holds, at now, a valid
// structural assignment whose role has a positive rule for permission. Only
// then must a structure source resolve the record's structural facts.
func StructuralCandidate(scope kernel.OrgScope, member string, assignments []Assignment, permission Permission, now time.Time) (bool, error) {
	if scope.Validate() != nil {
		return false, ErrAssignmentScope
	}
	if !canonicalID(member) || now.IsZero() {
		return false, ErrAssignmentInvalid
	}
	catalog := SystemCatalog()
	if _, err := catalog.Lookup(Owner, permission); err != nil {
		return false, err
	}
	for _, assignment := range assignments {
		v, err := assignment.Snapshot(scope)
		if err != nil {
			return false, err
		}
		if v.MembershipID != member || !v.Scope.Structural() {
			continue
		}
		valid, err := assignment.ValidAt(scope, now)
		if err != nil {
			return false, err
		}
		if !valid {
			continue
		}
		rule, err := catalog.Lookup(v.Role, permission)
		if err != nil {
			return false, err
		}
		if rule.Coverage() != Denied {
			return true, nil
		}
	}
	return false, nil
}

// SelfCandidate reports whether the member holds, at now, a valid SELF
// assignment whose role has a positive rule for permission. Only then must an
// assignee source say whether the record is assigned to the member
// (EMP-FLEET-006, B-BR-EMP-246).
func SelfCandidate(scope kernel.OrgScope, member string, assignments []Assignment, permission Permission, now time.Time) (bool, error) {
	if scope.Validate() != nil {
		return false, ErrAssignmentScope
	}
	if !canonicalID(member) || now.IsZero() {
		return false, ErrAssignmentInvalid
	}
	catalog := SystemCatalog()
	if _, err := catalog.Lookup(Owner, permission); err != nil {
		return false, err
	}
	for _, assignment := range assignments {
		v, err := assignment.Snapshot(scope)
		if err != nil {
			return false, err
		}
		if v.MembershipID != member || v.Scope != SelfScope {
			continue
		}
		valid, err := assignment.ValidAt(scope, now)
		if err != nil {
			return false, err
		}
		if !valid {
			continue
		}
		rule, err := catalog.Lookup(v.Role, permission)
		if err != nil {
			return false, err
		}
		if rule.Coverage() != Denied {
			return true, nil
		}
	}
	return false, nil
}

// scopeCovers applies BR-AUTH-004 to server-resolved facts. A structural
// scope never matches an empty snapshot value (B-BR-EMP-236/237); it opens a
// Collection, whose rows the owner filters by CollectionReach.
func scopeCovers(v AssignmentSnapshot, own bool, target ResourceFacts) bool {
	if target.Collection && v.Scope.Structural() {
		return true
	}
	switch v.Scope {
	case OrgScope:
		return true
	case SelfScope:
		return own
	case UnitScope:
		return target.UnitID != "" && target.UnitID == v.TargetID
	case CostCentreScope:
		return target.CostCentreID != "" && target.CostCentreID == v.TargetID
	case AssetScope:
		return target.AssetID != "" && target.AssetID == v.TargetID
	case TeamScope:
		return slices.Contains(target.Teams, v.TargetID)
	}
	return false
}

func (r ResourceFacts) Validate(scope kernel.OrgScope) error {
	if scope.Validate() != nil {
		return ErrAssignmentScope
	}
	if r.OrgID != scope.OrgID() {
		return ErrResourceNotFound
	}
	if _, err := kernel.ParseOrgID(r.ID); err != nil {
		return ErrAssignmentInvalid
	}
	for _, id := range []string{r.AuthoredBy, r.AssignedTo, r.TripDriver} {
		if id != "" {
			if _, err := kernel.ParseOrgID(id); err != nil {
				return ErrAssignmentInvalid
			}
		}
	}
	for _, id := range []string{r.UnitID, r.CostCentreID, r.AssetID} {
		if id != "" && !canonicalID(id) {
			return ErrAssignmentInvalid
		}
	}
	for i, id := range r.Teams {
		if !canonicalID(id) || slices.Contains(r.Teams[:i], id) {
			return ErrAssignmentInvalid
		}
	}
	if r.AgreementSide != "" && r.AgreementSide != FleetParty && r.AgreementSide != StationParty {
		return ErrAssignmentInvalid
	}
	// A list is the organization itself: it has no author, assignee or
	// structure that could stand for one of its rows.
	if r.Collection && (r.ID != scope.OrgID().String() || r.AuthoredBy != "" || r.AssignedTo != "" || r.TripDriver != "" ||
		r.UnitID != "" || r.CostCentreID != "" || r.AssetID != "" || len(r.Teams) != 0) {
		return ErrAssignmentInvalid
	}
	if r.RequestedRole != "" && !knownRole(r.RequestedRole) {
		return ErrUnknownRole
	}
	return nil
}

// CoveringRules proves only source role/period/scope restrictions over supplied
// current server facts. It never substitutes for membership/account, org/plan,
// verified proof, freshness or the owning record policy. Every returned rule
// retains its mandatory requirements; permissions do not remove restrictions.
func CoveringRules(scope kernel.OrgScope, member string, assignments []Assignment, permission Permission, target ResourceFacts, now time.Time) ([]Rule, error) {
	if err := target.Validate(scope); err != nil {
		return nil, err
	}
	if _, err := kernel.ParseOrgID(member); err != nil || now.IsZero() {
		return nil, ErrAssignmentInvalid
	}
	catalog := SystemCatalog()
	if _, err := catalog.Lookup(Owner, permission); err != nil {
		return nil, err
	}
	var result []Rule
	for _, assignment := range assignments {
		v, err := assignment.Snapshot(scope)
		if err != nil {
			return nil, err
		}
		if v.MembershipID != member {
			continue
		}
		valid, err := assignment.ValidAt(scope, now)
		if err != nil {
			return nil, err
		}
		if !valid {
			continue
		}
		rule, err := catalog.Lookup(v.Role, permission)
		if err != nil {
			return nil, err
		}
		if rule.Coverage() == Denied {
			continue
		}
		own := target.AuthoredBy == member || target.AssignedTo == member
		// The assignment scope and an own-records descriptor both apply: a
		// structural S cell needs an own record that also carries the scope.
		if !scopeCovers(v, own, target) || rule.Coverage() == OwnRecords && !own {
			continue
		}
		if !restrictionsCover(rule, member, target) {
			continue
		}
		result = append(result, rule)
	}
	if len(result) == 0 {
		return nil, &PermissionDenial{permission: permission}
	}
	return result, nil
}
func restrictionsCover(rule Rule, member string, target ResourceFacts) bool {
	for _, requirement := range rule.Requirements() {
		switch requirement {
		case ActiveMembership, LiveScopedAssignment, OrganizationAndPlan, RecordRules:
			// Independent gates remain required on the returned descriptor.
		case CannotAssignOwner:
			if target.RequestedRole == "" || target.RequestedRole == Owner {
				return false
			}
		case OwnTripsOnly:
			if target.TripDriver != member {
				return false
			}
		case RecordedTracksOnly:
			if !target.RecordedTrack {
				return false
			}
		case FleetSideOnly:
			if target.AgreementSide != FleetParty {
				return false
			}
		case StationSideOnly:
			if target.AgreementSide != StationParty {
				return false
			}
		case LiveStationAuthority:
			if !target.StationAuthorityLive {
				return false
			}
		default:
			return false
		}
	}
	return true
}
