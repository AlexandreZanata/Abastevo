package domain

import (
	"slices"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// Reach is the part of one organization-level list a member may see
// (B-BR-EMP-700). A row is inside it when All is true or when the row's own
// structural facts, exactly those that decide the read of that one record,
// name one of these units, cost centres, assets or teams. The zero value
// reaches nothing.
type Reach struct {
	privateAssignment
	All                               bool
	Units, CostCentres, Assets, Teams []string
}

// CollectionReach evaluates the same roles, periods, coverage and
// restrictions as CoveringRules over a Collection and returns which rows they
// cover. A member with an organization-wide grant reaches every row; an
// own-records rule reaches none, because a list states no author.
func CollectionReach(scope kernel.OrgScope, member string, assignments []Assignment, permission Permission, target ResourceFacts, now time.Time) (Reach, error) {
	if !target.Collection {
		return Reach{}, ErrAssignmentInvalid
	}
	if _, err := CoveringRules(scope, member, assignments, permission, target, now); err != nil {
		return Reach{}, err
	}
	var reach Reach
	for _, assignment := range assignments {
		// One assignment alone: it adds its own scope only if it covers.
		if _, err := CoveringRules(scope, member, []Assignment{assignment}, permission, target, now); err != nil {
			continue
		}
		v, err := assignment.Snapshot(scope)
		if err != nil {
			return Reach{}, err
		}
		switch v.Scope {
		case OrgScope:
			return Reach{All: true}, nil
		case UnitScope:
			reach.Units = append(reach.Units, v.TargetID)
		case CostCentreScope:
			reach.CostCentres = append(reach.CostCentres, v.TargetID)
		case AssetScope:
			reach.Assets = append(reach.Assets, v.TargetID)
		case TeamScope:
			reach.Teams = append(reach.Teams, v.TargetID)
		}
	}
	for _, ids := range []*[]string{&reach.Units, &reach.CostCentres, &reach.Assets, &reach.Teams} {
		slices.Sort(*ids)
		*ids = slices.Compact(*ids)
	}
	if reach.Empty() {
		return Reach{}, &PermissionDenial{permission: permission}
	}
	return reach, nil
}

// Empty reports a reach without any row.
func (r Reach) Empty() bool {
	return !r.All && len(r.Units)+len(r.CostCentres)+len(r.Assets)+len(r.Teams) == 0
}

// Equal reports the same reach; both sides come from CollectionReach, whose
// lists are sorted and without repetition.
func (r Reach) Equal(other Reach) bool {
	return r.All == other.All && slices.Equal(r.Units, other.Units) && slices.Equal(r.CostCentres, other.CostCentres) &&
		slices.Equal(r.Assets, other.Assets) && slices.Equal(r.Teams, other.Teams)
}
