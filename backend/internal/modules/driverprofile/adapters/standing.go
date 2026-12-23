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
	// Count gives the board of a month; a Tally shares it with the ranking.
	Count func(context.Context, domain.Month) (*domain.MonthBoard, error)
	// Reads bounds one account: the titles ask about up to maxOwnStations
	// stations. Nil sets no bound.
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
	q := db.New(database.PerValue{Querier: h.Pool})
	own, err := q.OwnMonthVisits(ctx, db.OwnMonthVisitsParams{Uf: state, City: city, Owner: owner, MonthStart: stamp(month.Start), MonthEnd: stamp(month.End)})
	if err != nil {
		return ownStanding{}, err
	}
	view := ownStanding{Month: month.Label, City: areaStanding{Visits: own.City}, State: areaStanding{Visits: own.State},
		Brazil: areaStanding{Visits: own.Brazil}, GuardianOf: []guardianTitle{}}
	if own.Alias != "" && own.RankedBrazil > 0 { // the ranking has this driver
		board, err := h.Count(ctx, month)
		if err != nil {
			return ownStanding{}, err
		}
		view.City = ranked(board, domain.Area{State: state, City: city}, own.Alias, own.RankedCity)
		view.State = ranked(board, domain.Area{State: state}, own.Alias, own.RankedState)
		view.Brazil = ranked(board, domain.Area{}, own.Alias, own.RankedBrazil)
	}
	view.GuardianOf, err = h.titles(ctx, q, owner, now)
	return view, err
}

// ranked gives no place to an area without a visit, and nobody is above the
// first place.
func ranked(board *domain.MonthBoard, area domain.Area, alias string, visits int64) areaStanding {
	standing := areaStanding{Visits: visits}
	if visits > 0 {
		place, above := board.Place(area, alias, visits)
		standing.Place = &place
		if place > 1 {
			standing.VisitsAbove = &above
		}
	}
	return standing
}

// titles lists the stations that the account leads, public or not.
func (h StandingHandler) titles(ctx context.Context, q *db.Queries, owner pgtype.UUID, now time.Time) ([]guardianTitle, error) {
	since := stamp(now.Add(-domain.GuardianWindow))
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
