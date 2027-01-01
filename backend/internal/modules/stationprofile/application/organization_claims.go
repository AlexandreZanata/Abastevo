package application

import (
	"context"
	"errors"
	"time"

	rep "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain/representation"
)

// OrganizationClaimStore resolves a trusted session and the locked catalog,
// organization, reviewer and verification facts. The transaction covers the
// candidate set, actor's open-claim quota, station grants and prior receipts.
// Roll back the whole change on any failure, including audit or notification
// persistence. There is deliberately no production binding before EMP-GOV-015
// and EMP-CLAIM-001.
type OrganizationClaimStore interface {
	WithClaimSet(context.Context, string, rep.Command, func(*rep.Records, rep.Principal, rep.Facts) error) error
}

type OrganizationClaims struct {
	Store OrganizationClaimStore
	Now   func() time.Time
	NewID func() (string, error)
}

var ErrRepresentationUnavailable = errors.New("stationprofile: organization representation unavailable")

// Execute releases a result only after the durable transaction commits.
// Session is an opaque server-side ticket, never a caller-selected role.
func (s OrganizationClaims) Execute(ctx context.Context, session string, c rep.Command) (rep.Result, error) {
	if ctx == nil || s.Store == nil || s.Now == nil || s.NewID == nil {
		return rep.Result{}, ErrRepresentationUnavailable
	}
	if err := ctx.Err(); err != nil {
		return rep.Result{}, err
	}
	if session == "" && c.Action != "badge" {
		return rep.Result{}, rep.ErrDenied
	}
	var result rep.Result
	called := false
	err := s.Store.WithClaimSet(ctx, session, c, func(records *rep.Records, by rep.Principal, facts rep.Facts) error {
		called = true
		var idErr error
		next := func() string {
			if idErr != nil {
				return ""
			}
			var key string
			key, idErr = s.NewID()
			if key == "" {
				idErr = ErrRepresentationUnavailable
			}
			return key
		}
		var err error
		result, err = records.Apply(rep.Run{By: by, Now: s.Now().UTC(), NewID: next, Facts: facts}, c)
		if idErr != nil {
			return ErrRepresentationUnavailable
		}
		if err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		return rep.Result{}, err
	}
	if !called {
		return rep.Result{}, ErrRepresentationUnavailable
	}
	return result, nil
}
