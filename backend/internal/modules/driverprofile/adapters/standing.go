package adapters

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/driverprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

// maxOwnStations bounds the stations checked for a guardian title.
const maxOwnStations = 50

// StandingHandler serves an account its own monthly place and guardian titles
// (B-BR-COIN-25). The answer never names another driver.
type StandingHandler struct {
	Pool *pgxpool.Pool
	Now  func() time.Time
	// Session resolves (family_id, access_token) to the live account.
	Session func(ctx context.Context, family, access string) (string, error)
	// Reads bounds one account: a place in Brazil counts every visit of the
	// month. Nil sets no bound.
	Reads *readlimit.Allowance[string]
}

func (h StandingHandler) RegisterRoutes(r chi.Router) {
	r.Post("/v1/community/drivers/standing", h.standing)
}

type areaStanding struct {
	Place       *int64 `json:"place"`
	Visits      int64  `json:"visits"`
	VisitsAbove *int64 `json:"visits_above"`
}

type guardianTitle struct {
	StationID   string `json:"station_id"`
	StationName string `json:"station_name"`
	Days        int32  `json:"days"`
}

type ownStanding struct {
	Month      string          `json:"month"`
	City       areaStanding    `json:"city"`
	State      areaStanding    `json:"state"`
	Brazil     areaStanding    `json:"brazil"`
	GuardianOf []guardianTitle `json:"guardian_of"`
}

func (h StandingHandler) standing(w http.ResponseWriter, r *http.Request) {
	var input struct {
		credentials
		State string `json:"state"`
		City  string `json:"municipality_code"`
	}
	if err := command(r, 2048, &input, &input.credentials); err != nil {
		failure(w, r, err)
		return
	}
	if input.City == "" || !domain.ValidScope(input.State, input.City) {
		failure(w, r, errInvalid)
		return
	}
	if h.Session == nil {
		failure(w, r, ErrUnauthorized)
		return
	}
	account, err := h.Session(r.Context(), input.Family, input.Token)
	if err != nil {
		failure(w, r, err)
		return
	}
	if h.Reads != nil {
		if wait := h.Reads.Spend(account); wait > 0 {
			failure(w, r, &QuotaError{RetryAfterSeconds: int(wait/time.Second) + 1})
			return
		}
	}
	view, err := h.read(r.Context(), account, input.State, input.City)
	if err != nil {
		failure(w, r, err)
		return
	}
	respond(w, r, view)
}

func (h StandingHandler) read(ctx context.Context, account, state, city string) (ownStanding, error) {
	var owner pgtype.UUID
	if owner.Scan(account) != nil {
		return ownStanding{}, ErrUnauthorized
	}
	now := h.Now()
	month, err := parseMonth("", now)
	if err != nil {
		return ownStanding{}, err
	}
	start, end := pgtype.Timestamptz{Time: month.Start, Valid: true}, pgtype.Timestamptz{Time: month.End, Valid: true}
	q := db.New(database.PerValue{Querier: h.Pool})
	own, err := q.OwnMonthVisits(ctx, db.OwnMonthVisitsParams{Uf: state, City: city, Owner: owner, MonthStart: start, MonthEnd: end})
	if err != nil {
		return ownStanding{}, err
	}
	view := ownStanding{Month: month.Label, City: areaStanding{Visits: own.City}, State: areaStanding{Visits: own.State},
		Brazil: areaStanding{Visits: own.Brazil}, GuardianOf: []guardianTitle{}}
	if own.Brazil > 0 { // without a visit there is no place to look for
		rank, err := q.MonthlyStanding(ctx, db.MonthlyStandingParams{Uf: state, City: city, MonthStart: start, MonthEnd: end, Owner: owner})
		switch {
		case err == nil:
			view.City = ranked(rank.CityPlace, rank.City, rank.CityAbove)
			view.State = ranked(rank.StatePlace, rank.State, rank.StateAbove)
			view.Brazil = ranked(rank.BrazilPlace, rank.Brazil, rank.BrazilAbove)
		case !errors.Is(err, pgx.ErrNoRows):
			return ownStanding{}, err
		}
	}
	view.GuardianOf, err = h.titles(ctx, q, owner, now)
	return view, err
}

// ranked gives no place to an area without a visit, and nobody is above the
// first place.
func ranked(place, visits, above int64) areaStanding {
	area := areaStanding{Visits: visits}
	if visits > 0 {
		area.Place = &place
		if place > 1 {
			area.VisitsAbove = &above
		}
	}
	return area
}

// titles lists the stations that the account leads, public or not.
func (h StandingHandler) titles(ctx context.Context, q *db.Queries, owner pgtype.UUID, now time.Time) ([]guardianTitle, error) {
	since := pgtype.Timestamptz{Time: now.Add(-domain.GuardianWindow), Valid: true}
	stations, err := q.OwnStationDays(ctx, db.OwnStationDaysParams{Owner: owner, Since: since, MinDays: domain.GuardianDays, MaxRows: maxOwnStations})
	if err != nil {
		return nil, err
	}
	titles := []guardianTitle{}
	for _, station := range stations {
		leader, err := q.StationLeader(ctx, db.StationLeaderParams{StationID: station.ID, Since: since, MinDays: domain.GuardianDays})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if leader.AccountID == owner.String() {
			titles = append(titles, guardianTitle{station.ID.String(), station.DisplayName, leader.Days})
		}
	}
	return titles, nil
}
