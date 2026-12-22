package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fueling"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const placeTarget = "fueling.place"

const placeLinkedAction = placeTarget + ".linked"

func readPlace(ctx context.Context, queries *q.Queries, org, fueling string) (app.Place, error) {
	row, err := queries.FuelingPlace(ctx, q.FuelingPlaceParams{OrgID: org, FuelingID: fueling})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Place{}, app.ErrNotFound
	}
	return app.Place{TypedName: row.TypedName, Revision: row.Revision, SupplierID: row.SupplierID, SupplierName: row.SupplierName}, err
}

var _ app.PlaceService = ReviewStore{}

// LinkPlace appends one link. It changes no amount, state or typed text, so it
// is open in every review state and in a closed month.
func (s ReviewStore) LinkPlace(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string, input app.PlaceLink) (int64, bool, error) {
	if err := s.validate(scope, actor, member, fueling); err != nil {
		return 0, false, err
	}
	if !audit.ValidID(operation) || input.Expected < 0 || input.SupplierID != "" && !audit.ValidID(input.SupplierID) {
		return 0, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	request, err := json.Marshal([]any{1, org, fueling, input})
	if err != nil {
		return 0, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(request)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: placeLinkedAction, TargetType: placeTarget, TargetID: fueling, RequestHash: hex.EncodeToString(hash[:])}
	var revision int64
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckFuelingPlaceTx(ctx, tx, scope, actor, member, true); err != nil {
			return err
		}
		queries := q.New(tx)
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, _ pgx.Tx) error {
			place, err := readPlace(ctx, queries, org, fueling)
			if err != nil {
				return err
			}
			if place.Revision != input.Expected {
				return review.ErrConflict
			}
			if place.SupplierID == input.SupplierID {
				return review.ErrInvalid
			}
			return queries.LinkFuelingPlace(ctx, q.LinkFuelingPlaceParams{OrgID: org, FuelingID: fueling, Revision: place.Revision + 1, SupplierID: input.SupplierID, OperationID: operation, Member: member})
		})
		if err != nil {
			return err
		}
		row, err := queries.ReadFuelingPlaceLink(ctx, q.ReadFuelingPlaceLinkParams{OrgID: org, FuelingID: fueling, OperationID: operation})
		revision = row.Revision
		return err
	})
	if err != nil {
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) {
			switch dbErr.Code {
			case "23505": // Another person linked it first.
				return 0, false, review.ErrConflict
			case "23514": // The supplier is archived or belongs to nobody here.
				return 0, false, review.ErrInvalid
			}
		}
		return 0, false, err
	}
	return revision, replayed, nil
}
