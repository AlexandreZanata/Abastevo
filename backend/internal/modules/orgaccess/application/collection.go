package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// CollectionResource resolves one organization-level list whose owner filters
// every row by the member's reach (B-BR-EMP-700). A route that uses it must
// read through WithinReach: an owner that does not prove the reach in its own
// transaction still refuses a member without an organization-wide grant.
type CollectionResource struct{}

func (CollectionResource) Resolve(_ context.Context, scope kernel.OrgScope, _ Subject) (d.ResourceFacts, error) {
	if scope.Validate() != nil {
		return d.ResourceFacts{}, ErrUnavailable
	}
	return d.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String(), Collection: true}, nil
}

// WithinReach runs one list between two proofs of the member's current reach
// in the same transaction. A reach that is empty or that changed while the
// rows were read (a grant whose period ended) publishes nothing.
func WithinReach(prove func() (d.Reach, error), list func(d.Reach) error) error {
	reach, err := prove()
	if err != nil {
		return err
	}
	if reach.Empty() {
		return ErrUnavailable
	}
	if err := list(reach); err != nil {
		return err
	}
	again, err := prove()
	if err != nil {
		return err
	}
	if !again.Equal(reach) {
		return ErrUnavailable
	}
	return nil
}
