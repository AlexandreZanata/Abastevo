package adapters

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/driverprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// MonthlyHandler serves the monthly ranking and the guardian of a station
// (B-BR-COIN-23, -24).
type MonthlyHandler struct {
	Pool *pgxpool.Pool
	Now  func() time.Time
	// ShowsGuardian tells whether an account made its title public.
	ShowsGuardian func(ctx context.Context, accountID string) (bool, error)
}

func (h MonthlyHandler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/community/drivers/monthly", h.monthly)
	r.Get("/v1/stations/{station_id}/guardian", h.guardian)
}

type monthlyDriver struct {
	Alias    string  `json:"public_alias"`
	Name     *string `json:"public_name"`
	Visits   int64   `json:"visits"`
	HasPhoto bool    `json:"has_photo"`
}

type guardian struct {
	Alias    string  `json:"public_alias"`
	Name     *string `json:"public_name"`
	Days     int32   `json:"days"`
	HasPhoto bool    `json:"has_photo"`
}

var errZone = errors.New("the Brasília time zone is missing")

// parseMonth reads a month of Brasília; an empty value is the month of now.
func parseMonth(value string, now time.Time) (domain.Month, error) {
	zone, ok := kernel.LoadTimeZone("America/Sao_Paulo")
	if !ok {
		return domain.Month{}, errZone
	}
	month, ok := domain.ParseMonth(value, now, zone)
	if !ok {
		return domain.Month{}, errInvalid
	}
	return month, nil
}

func (h MonthlyHandler) monthly(w http.ResponseWriter, r *http.Request) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(params["month"]) > 1 || params.Has("month") && params.Get("month") == "" {
		failure(w, r, errInvalid)
		return
	}
	month, err := parseMonth(params.Get("month"), h.Now())
	if err != nil {
		failure(w, r, err)
		return
	}
	params.Del("month")
	scope, err := query(params.Encode())
	if err != nil {
		failure(w, r, err)
		return
	}
	rows, err := db.New(database.PerValue{Querier: h.Pool}).MonthlyDrivers(r.Context(), db.MonthlyDriversParams{
		MonthStart: pgtype.Timestamptz{Time: month.Start, Valid: true}, MonthEnd: pgtype.Timestamptz{Time: month.End, Valid: true},
		Uf: scope.Uf, City: scope.City, MaxRows: scope.MaxRows,
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	items := make([]monthlyDriver, len(rows))
	for i, row := range rows {
		items[i] = monthlyDriver{row.Alias, publicName(row.PublicName), row.Visits, row.HasPhoto}
	}
	respond(w, r, map[string]any{"month": month.Label, "items": items})
}

// guardian answers null for every reason alike: no leader, an unknown station
// and a leader whose title is not public (B-BR-COIN-24).
func (h MonthlyHandler) guardian(w http.ResponseWriter, r *http.Request) {
	var station pgtype.UUID
	if r.URL.RawQuery != "" || station.Scan(chi.URLParam(r, "station_id")) != nil {
		failure(w, r, errInvalid)
		return
	}
	title, err := h.stationGuardian(r.Context(), station)
	if err != nil {
		failure(w, r, err)
		return
	}
	respond(w, r, map[string]*guardian{"guardian": title})
}

func (h MonthlyHandler) stationGuardian(ctx context.Context, station pgtype.UUID) (*guardian, error) {
	leader, err := db.New(database.PerValue{Querier: h.Pool}).StationLeader(ctx, db.StationLeaderParams{
		StationID: station, Since: pgtype.Timestamptz{Time: h.Now().Add(-domain.GuardianWindow), Valid: true}, MinDays: domain.GuardianDays,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	shown, err := h.ShowsGuardian(ctx, leader.AccountID)
	if err != nil || !shown {
		return nil, err
	}
	return &guardian{leader.Alias, publicName(leader.PublicName), leader.Days, leader.HasPhoto}, nil
}

func publicName(name pgtype.Text) *string {
	if !name.Valid {
		return nil
	}
	return &name.String
}
