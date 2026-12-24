package read

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	community "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/community"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// Coordinates is the public pin of a station.
type Coordinates struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// Mission is one station that needs a price, with public facts only.
type Mission struct {
	StationID   string            `json:"station_id"`
	StationName string            `json:"station_name"`
	Address     map[string]string `json:"station_address"`
	// Coordinates is nil for a station without a pin.
	Coordinates *Coordinates `json:"coordinates"`
	// DistanceM is nil when the reader sent no position.
	DistanceM *float64 `json:"distance_m"`
	// LastPriceDay is the day in Brasília of the last community price.
	LastPriceDay *string `json:"last_price_day"`
}

// CityGoal counts the active stations of a city and those with a validated
// price received from start to end (B-BR-COIN-21).
func (r *Reader) CityGoal(ctx context.Context, city application.City, start, end time.Time) (application.CityGoal, error) {
	row, err := community.New(database.PerValue{Querier: r.pool}).CityGoal(ctx, community.CityGoalParams{
		State: city.State, MunicipalityCode: city.Municipality, WeekStart: pgTime(start), WeekEnd: pgTime(end),
	})
	return application.CityGoal{Stations: int(row.Stations), Updated: int(row.Updated)}, err
}

// CityMissions lists the stations of a city that need a price, by name. next
// is the key of the following page (B-BR-COIN-22).
func (r *Reader) CityMissions(ctx context.Context, f application.CityMissions) (items []Mission, next string, err error) {
	after, err := optionalUUID(f.AfterID)
	if err != nil {
		return nil, "", err
	}
	rows, err := community.New(database.PerValue{Querier: r.pool}).CityMissions(ctx, community.CityMissionsParams{
		State: f.State, MunicipalityCode: f.Municipality, AfterID: after,
		Since: pgTime(r.clock().Add(-application.MissionStaleAfter)), LimitPlusOne: int32(f.Limit + 1),
	})
	if err != nil {
		return nil, "", err
	}
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		next = uuidString(rows[f.Limit-1].ID)
	}
	items = make([]Mission, len(rows))
	for i, row := range rows {
		var pin *Coordinates
		if row.HasPin {
			pin = &Coordinates{Lat: row.Lat, Lon: row.Lon}
		}
		if items[i], err = mission(row.ID, row.DisplayName, row.Address, pin, nil, row.LastPriceAt); err != nil {
			return nil, "", err
		}
	}
	return items, next, nil
}

// NearbyMissions lists the closest stations that need a price (B-BR-COIN-22).
func (r *Reader) NearbyMissions(ctx context.Context, f application.NearbyMissions) (items []Mission, next string, err error) {
	after, err := optionalUUID(f.AfterID)
	if err != nil {
		return nil, "", err
	}
	rows, err := community.New(database.PerValue{Querier: r.pool}).NearbyMissions(ctx, community.NearbyMissionsParams{
		Lat: f.Lat, Lon: f.Lon, RadiusM: float64(f.RadiusM), AfterDistance: f.AfterDistance, AfterID: after,
		Since: pgTime(r.clock().Add(-application.MissionStaleAfter)), LimitPlusOne: int32(f.Limit + 1),
	})
	if err != nil {
		return nil, "", err
	}
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		last := rows[f.Limit-1]
		next = application.NearbyMissionKey(last.DistanceM, uuidString(last.ID))
	}
	items = make([]Mission, len(rows))
	for i, row := range rows {
		if items[i], err = mission(row.ID, row.DisplayName, row.Address, &Coordinates{Lat: row.Lat, Lon: row.Lon}, &row.DistanceM, row.LastPriceAt); err != nil {
			return nil, "", err
		}
	}
	return items, next, nil
}

func mission(id pgtype.UUID, name string, rawAddress []byte, pin *Coordinates, distance *float64, last pgtype.Timestamptz) (Mission, error) {
	address, err := publicAddress(rawAddress)
	if err != nil {
		return Mission{}, err
	}
	m := Mission{StationID: uuidString(id), StationName: kernel.PublicStationName(name, ""), Address: address, Coordinates: pin, DistanceM: distance}
	if last.Valid {
		zone, ok := kernel.LoadTimeZone("America/Sao_Paulo")
		if !ok {
			return Mission{}, errors.New("read: the Brasília time zone is missing")
		}
		day := last.Time.In(zone).Format(time.DateOnly)
		m.LastPriceDay = &day
	}
	return m, nil
}

func optionalUUID(text string) (pgtype.UUID, error) {
	if text == "" {
		return pgtype.UUID{}, nil
	}
	return mustUUID(text)
}
