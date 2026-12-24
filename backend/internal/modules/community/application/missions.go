package application

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
)

// MissionStaleAfter: a station without a community price for this long needs
// one (B-BR-COIN-22).
const MissionStaleAfter = 7 * 24 * time.Hour

// Bounds of a mission search. The radius follows the nearby station read.
const (
	MaxMissions          = 50
	DefaultMissionRadius = 3000
	minMissionRadius     = 100
	maxMissionRadius     = 15000
)

var ErrMissionFilter = errors.New("community: invalid city or mission filter")

// City is one canonical municipality with its matching state.
type City struct{ State, Municipality string }

// ValidateCity accepts one municipality of one state.
func ValidateCity(state, municipality string) (City, error) {
	f, err := ValidateFeed(state, municipality, "GASOLINE_REGULAR", "recent", 1, "")
	if err != nil {
		return City{}, ErrMissionFilter
	}
	return City{State: f.State, Municipality: f.Municipality}, nil
}

// CityGoal is the progress of one city in one week (B-BR-COIN-21).
type CityGoal struct{ Stations, Updated int }

// Goal is how many stations the city should update in the week.
func (g CityGoal) Goal() int { return domain.WeeklyGoal(g.Stations) }

// CityMissions asks for the stations of a city that need a price, by name.
type CityMissions struct {
	City
	Limit   int
	AfterID string
}

// ValidateCityMissions bounds a page. lastKey is the station that ended the
// previous one.
func ValidateCityMissions(city City, limit int, lastKey string) (CityMissions, error) {
	if limit < 1 || limit > MaxMissions || lastKey != "" && !feedID.MatchString(lastKey) {
		return CityMissions{}, ErrMissionFilter
	}
	return CityMissions{City: city, Limit: limit, AfterID: lastKey}, nil
}

// NearbyMissions asks for the closest stations that need a price. The position
// is used to answer and is never kept, counted or logged.
type NearbyMissions struct {
	Lat, Lon       float64
	RadiusM, Limit int
	AfterDistance  float64
	AfterID        string
}

// ValidateNearbyMissions bounds a page. lastKey comes from NearbyMissionKey.
func ValidateNearbyMissions(lat, lon float64, radiusM, limit int, lastKey string) (NearbyMissions, error) {
	// Written as "inside" so NaN, which fails every comparison, is refused.
	if !(lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180) ||
		radiusM < minMissionRadius || radiusM > maxMissionRadius || limit < 1 || limit > MaxMissions {
		return NearbyMissions{}, ErrMissionFilter
	}
	f := NearbyMissions{Lat: lat, Lon: lon, RadiusM: radiusM, Limit: limit}
	if lastKey == "" {
		return f, nil
	}
	distance, id, _ := strings.Cut(lastKey, ":")
	after, err := strconv.ParseFloat(distance, 64)
	if err != nil || !(after >= 0) || !feedID.MatchString(id) {
		return NearbyMissions{}, ErrMissionFilter
	}
	f.AfterDistance, f.AfterID = after, id
	return f, nil
}

// NearbyMissionKey is the place of the last station of a page.
func NearbyMissionKey(distanceM float64, stationID string) string {
	return strconv.FormatFloat(distanceM, 'g', -1, 64) + ":" + stationID
}
