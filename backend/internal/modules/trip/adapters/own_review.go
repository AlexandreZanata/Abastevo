package adapters

import (
	"context"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/trip"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// OwnFieldEntries reads only the submitter's field segment. Recheck the same
// current membership on both sides of the SQL read in the RLS transaction.
func (s *HandoverStore) OwnFieldEntries(ctx context.Context, scope kernel.OrgScope, actor app.ReviewActor, member, tripID string) ([]app.ReviewEntry, error) {
	if !s.ready() {
		return nil, app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !canonicalID(member) {
		return nil, app.ErrReviewUnauthorized
	}
	if !canonicalID(tripID) {
		return nil, app.ErrNotFound
	}
	var entries []app.ReviewEntry
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		reader, err := s.Authority.CheckTripHandoverTx(ctx, tx, scope, actor, member, member, app.OwnTripsAction)
		if err != nil {
			return err
		}
		rows, err := q.New(tx).OwnTripFieldReview(ctx, q.OwnTripFieldReviewParams{OrgID: scope.OrgID().String(), TripID: tripID, MemberID: member})
		if err != nil {
			return err
		}
		entries = make([]app.ReviewEntry, 0, len(rows))
		for _, row := range rows {
			e, err := entryOf(row.Sequence, row.Revision, row.Kind, row.State, row.Reason, row.ActorMembershipID, row.ActorEmployeeID, row.OperationID, row.RecordedAt)
			if err != nil {
				return err
			}
			entries = append(entries, e)
		}
		again, err := s.Authority.CheckTripHandoverTx(ctx, tx, scope, actor, member, member, app.OwnTripsAction)
		if err != nil {
			return err
		}
		if reader != again || reader.MembershipID != member {
			return app.ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return nil, reviewFailure(ctx, err)
	}
	return entries, nil
}
