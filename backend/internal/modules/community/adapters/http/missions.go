package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	communityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/read"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// MissionReads is the storage of the city goal and the missions.
type MissionReads interface {
	CityGoal(context.Context, application.City, time.Time, time.Time) (application.CityGoal, error)
	CityMissions(context.Context, application.CityMissions) ([]communityread.Mission, string, error)
	NearbyMissions(context.Context, application.NearbyMissions) ([]communityread.Mission, string, error)
}

// MissionsHandler answers which stations need a price (B-BR-COIN-21, -22). It
// works with the coin program on or off and knows nothing about an account.
type MissionsHandler struct {
	Reads   MissionReads
	Secrets []byte
	Now     func() time.Time
	// Week returns the bounds of the week that counts for the goal.
	Week func(time.Time) (start, end time.Time)
	// Coins is what a visit to such a station earns; nil while the program is off.
	Coins *int
}

func (h MissionsHandler) RegisterRoutes(r chi.Router) {
	r.Get("/v1/community/goal", h.goal)
	r.Get("/v1/community/missions", h.missions)
}

func (h MissionsHandler) goal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	city, err := application.ValidateCity(q.Get("state"), q.Get("municipality_code"))
	if err != nil {
		httpapi.WriteError(w, r, http.StatusBadRequest, "community.bad-goal-filter", "city invalid", nil)
		return
	}
	now := h.Now()
	start, end := h.Week(now)
	progress, err := h.Reads.CityGoal(r.Context(), city, start, end)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "community.goal-unavailable", "try again later", nil)
		return
	}
	body, _ := json.Marshal(map[string]any{
		"state": city.State, "municipality_code": city.Municipality,
		"week_starts_at": start.UTC().Format(time.RFC3339), "week_ends_at": end.UTC().Format(time.RFC3339),
		"stations": progress.Stations, "updated": progress.Updated, "goal": progress.Goal(),
		"generated_at": now.UTC().Format(time.RFC3339),
	})
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", body)
}

// missions reads by position or by city. The position is neither repeated in
// the answer nor kept; the cursor holds only the distance and the station.
func (h MissionsHandler) missions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	refuse := func() {
		httpapi.WriteError(w, r, http.StatusBadRequest, "community.bad-missions-filter", "send a position or a city, and a valid radius_m and limit", nil)
	}
	limit, err := intParam(q.Get("limit"), 20)
	if err != nil {
		refuse()
		return
	}
	byPosition := q.Get("lat") != "" || q.Get("lon") != "" || q.Get("radius_m") != ""
	byCity := q.Get("state") != "" || q.Get("municipality_code") != ""
	if byPosition == byCity {
		refuse()
		return
	}
	now := h.Now()
	// page reads the rows after key; an empty key is the first page.
	var page func(key string) ([]communityread.Mission, string, error)
	var fh string
	if byPosition {
		lat, latErr := strconv.ParseFloat(q.Get("lat"), 64)
		lon, lonErr := strconv.ParseFloat(q.Get("lon"), 64)
		radius, radiusErr := intParam(q.Get("radius_m"), application.DefaultMissionRadius)
		if latErr != nil || lonErr != nil || radiusErr != nil {
			refuse()
			return
		}
		if _, err = application.ValidateNearbyMissions(lat, lon, radius, limit, ""); err != nil {
			refuse()
			return
		}
		fh = httpapi.FilterHash("missions-nearby-v1", q.Get("lat"), q.Get("lon"), strconv.Itoa(radius), strconv.Itoa(limit))
		page = func(key string) ([]communityread.Mission, string, error) {
			f, err := application.ValidateNearbyMissions(lat, lon, radius, limit, key)
			if err != nil {
				return nil, "", err
			}
			return h.Reads.NearbyMissions(r.Context(), f)
		}
	} else {
		city, err := application.ValidateCity(q.Get("state"), q.Get("municipality_code"))
		if err == nil {
			_, err = application.ValidateCityMissions(city, limit, "")
		}
		if err != nil {
			refuse()
			return
		}
		fh = httpapi.FilterHash("missions-city-v1", city.State, city.Municipality, strconv.Itoa(limit))
		page = func(key string) ([]communityread.Mission, string, error) {
			f, err := application.ValidateCityMissions(city, limit, key)
			if err != nil {
				return nil, "", err
			}
			return h.Reads.CityMissions(r.Context(), f)
		}
	}
	key, err := httpapi.ParseCursor(h.Secrets, q.Get("cursor"), fh, now)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusBadRequest, "community.bad-missions-cursor", "cursor invalid, expired or changed", nil)
		return
	}
	items, key, err := page(key)
	if err != nil {
		httpapi.WriteError(w, r, http.StatusServiceUnavailable, "community.missions-unavailable", "try again later", nil)
		return
	}
	var next *string
	if key != "" {
		sealed := httpapi.Seal(h.Secrets, fh, key, now)
		next = &sealed
	}
	body, _ := json.Marshal(map[string]any{
		"items": append([]communityread.Mission{}, items...), "next_cursor": next, "coins": h.Coins, "generated_at": now.UTC().Format(time.RFC3339),
	})
	httpapi.WriteJSON(w, r, http.StatusOK, "no-store", body)
}

func intParam(raw string, fallback int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}
