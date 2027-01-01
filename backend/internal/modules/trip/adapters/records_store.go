package adapters

import (
	"context"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/trip"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ReadAuthority proves trip.trip.read inside the owning transaction: over one
// stored trip, or over the list with the reach it filters by (B-BR-EMP-700).
type ReadAuthority interface {
	CheckTripReadTx(context.Context, pgx.Tx, kernel.OrgScope, app.ReviewActor, string, string) (app.Reviewer, error)
	TripReadReachTx(context.Context, pgx.Tx, kernel.OrgScope, app.ReviewActor, string) (permissions.Reach, error)
}

// TripImplements answers the implements attached to a trip's asset when the
// trip started (BR-FLEET-033).
type TripImplements interface {
	ImplementsAtStartDBTX(context.Context, syncapp.DBTX, kernel.OrgScope, string) ([]string, error)
}

// RecordsStore reads every stored trip for the company (EMP-TRIP-006,
// B-BR-EMP-703..706). It writes nothing.
type RecordsStore struct {
	Pool       *pgxpool.Pool
	Authority  ReadAuthority
	Reports    app.TimelineReports
	Implements TripImplements
}

var _ app.RecordsRepository = (*RecordsStore)(nil)

func (s *RecordsStore) ready(scope kernel.OrgScope, actor app.ReviewActor, member string) error {
	if s == nil || s.Pool == nil || absent(s.Authority) || absent(s.Reports) || absent(s.Implements) {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !canonicalID(member) {
		return app.ErrReviewUnauthorized
	}
	return nil
}

// heldRecords counts, by trip, the held records that wait for a decision.
func heldRecords(ctx context.Context, queries *q.Queries, org string, trips []string) (map[string]int64, error) {
	held := map[string]int64{}
	if len(trips) == 0 {
		return held, nil
	}
	rows, err := queries.TripHeldRecords(ctx, q.TripHeldRecordsParams{OrgID: org, TripIds: trips})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		held[row.TripID] = row.Held
	}
	return held, nil
}

// ListTrips returns one page of the trips within the member's reach, latest
// start first.
func (s *RecordsStore) ListTrips(ctx context.Context, scope kernel.OrgScope, actor app.ReviewActor, member string, filter app.TripFilter) (app.TripPage, error) {
	if err := s.ready(scope, actor, member); err != nil {
		return app.TripPage{}, err
	}
	if err := filter.Validate(); err != nil {
		return app.TripPage{}, err
	}
	org := scope.OrgID().String()
	search, key := filter.SearchTerms()
	var page app.TripPage
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		return access.WithinReach(func() (permissions.Reach, error) { return s.Authority.TripReadReachTx(ctx, tx, scope, actor, member) }, func(reach permissions.Reach) error {
			queries := q.New(tx)
			rows, err := queries.TripList(ctx, q.TripListParams{OrgID: org, ReachAll: reach.All, ReachUnits: reach.Units, ReachCostCentres: reach.CostCentres, ReachAssets: reach.Assets, ReachTeams: reach.Teams,
				Operational: string(filter.Operational), Review: string(filter.Review), FromDay: filter.FromDay, ToDay: filter.ToDay, Search: search, SearchKey: key,
				AfterID: filter.AfterID, RowLimit: int32(filter.Limit + 1)})
			if err != nil {
				return err
			}
			page = app.TripPage{Items: make([]app.TripItem, 0, min(len(rows), filter.Limit))}
			trips := make([]string, 0, min(len(rows), filter.Limit))
			for i, row := range rows {
				if i == filter.Limit {
					page.NextID = page.Items[i-1].TripID
					break
				}
				started, ok := exact(row.OccurredAt, row.OccurredSubmicro)
				if !ok {
					return app.ErrUnavailable
				}
				item := app.TripItem{TripID: row.ID, AssetID: row.AssetID, AssetLabel: row.AssetLabel, ResponsibleMembershipID: row.ResponsibleMembershipID, ResponsibleName: row.ResponsibleName,
					StartedAt: started, EndedBy: app.EndKind(row.EndKind), ReportingDay: row.ReportingDay, Operational: trip.State(row.State), Review: trip.ReviewState(row.ReviewState)}
				if row.EndedAt.Valid {
					ended, ok := exact(row.EndedAt, row.EndedSubmicro)
					if !ok {
						return app.ErrUnavailable
					}
					item.EndedAt = &ended
				}
				page.Items, trips = append(page.Items, item), append(trips, row.ID)
			}
			held, err := heldRecords(ctx, queries, org, trips)
			if err != nil {
				return err
			}
			for i := range page.Items {
				page.Items[i].HeldRecords = held[page.Items[i].TripID]
			}
			return nil
		})
	})
	if err != nil {
		return app.TripPage{}, reviewFailure(ctx, err)
	}
	return page, nil
}

// ReadTrip returns one trip with its timeline under the authority proved
// before and after the read.
func (s *RecordsStore) ReadTrip(ctx context.Context, scope kernel.OrgScope, actor app.ReviewActor, member, tripID string) (app.TripView, error) {
	if err := s.ready(scope, actor, member); err != nil {
		return app.TripView{}, err
	}
	if !canonicalID(tripID) {
		return app.TripView{}, app.ErrNotFound
	}
	org := scope.OrgID().String()
	var view app.TripView
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		reader, err := s.Authority.CheckTripReadTx(ctx, tx, scope, actor, member, tripID)
		if err != nil {
			return err
		}
		queries := q.New(tx)
		record, err := (&Store{}).ReadTripTx(ctx, tx, scope, tripID)
		if err != nil {
			return err
		}
		entries, err := reviewEntries(ctx, queries, scope, tripID)
		if err != nil {
			return err
		}
		amendments, err := amendmentRecords(ctx, queries, scope, tripID)
		if err != nil {
			return err
		}
		timeline, err := (&EventStore{Reports: s.Reports}).TimelineTx(ctx, tx, scope, tripID)
		if err != nil {
			return err
		}
		label, err := queries.TripAssetLabel(ctx, q.TripAssetLabelParams{OrgID: org, ID: record.AssetID})
		if err != nil {
			return err
		}
		held, err := heldRecords(ctx, queries, org, []string{tripID})
		if err != nil {
			return err
		}
		responsible, _ := record.Responsible()
		people := []string{responsible}
		for _, h := range record.Handovers {
			people = append(people, h.FromMembershipID, h.ToMembershipID)
		}
		rows, err := queries.TripPeopleNames(ctx, q.TripPeopleNamesParams{OrgID: org, MembershipIds: people})
		if err != nil {
			return err
		}
		names := map[string]string{}
		for _, row := range rows {
			names[row.MembershipID] = row.DisplayName
		}
		if view, err = app.NewTripView(scope, app.TripItem{AssetLabel: label, HeldRecords: held[tripID]}, record, entries, amendments, timeline, names); err != nil {
			return err
		}
		if view.ImplementIDs, err = s.Implements.ImplementsAtStartDBTX(ctx, tx, scope, tripID); err != nil {
			return err
		}
		again, err := s.Authority.CheckTripReadTx(ctx, tx, scope, actor, member, tripID)
		if err != nil {
			return err
		}
		if again != reader {
			return app.ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return app.TripView{}, reviewFailure(ctx, err)
	}
	return view, nil
}
