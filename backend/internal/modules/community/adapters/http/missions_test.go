package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	communityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/read"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
)

type fakeMissions struct {
	goal   application.CityGoal
	city   []application.CityMissions
	nearby []application.NearbyMissions
	next   string
	err    error
}

func (f *fakeMissions) CityGoal(context.Context, application.City, time.Time, time.Time) (application.CityGoal, error) {
	return f.goal, f.err
}

func (f *fakeMissions) CityMissions(_ context.Context, m application.CityMissions) ([]communityread.Mission, string, error) {
	f.city = append(f.city, m)
	return nil, f.next, f.err
}

func (f *fakeMissions) NearbyMissions(_ context.Context, m application.NearbyMissions) ([]communityread.Mission, string, error) {
	f.nearby = append(f.nearby, m)
	return nil, f.next, f.err
}

func missionServer(reads *fakeMissions, coins *int) func(path string) (int, map[string]any, http.Header) {
	r := chi.NewRouter()
	start := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	MissionsHandler{Reads: reads, Secrets: []byte("synthetic-cursor-secret-synthetic"), Now: time.Now, Coins: coins,
		Week: func(time.Time) (time.Time, time.Time) { return start, start.AddDate(0, 0, 7) }}.RegisterRoutes(r)
	return func(path string) (int, map[string]any, http.Header) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body, w.Header()
	}
}

func TestCityGoalAnswer_COIN21(t *testing.T) {
	reads := &fakeMissions{goal: application.CityGoal{Stations: 40, Updated: 12}}
	get := missionServer(reads, nil)
	code, body, head := get("/v1/community/goal?state=MT&municipality_code=5103403")
	if code != 200 || head.Get("Cache-Control") != "no-store" || body["stations"] != 40.0 || body["updated"] != 12.0 || body["goal"] != 10.0 ||
		body["week_starts_at"] != "2026-12-21T03:00:00Z" || body["week_ends_at"] != "2026-12-28T03:00:00Z" {
		t.Fatalf("%d %v %v", code, body, head)
	}
	for _, bad := range []string{"", "?state=MT", "?municipality_code=5103403", "?state=XX&municipality_code=5103403", "?state=MT&municipality_code=1"} {
		if code, _, _ := get("/v1/community/goal" + bad); code != 400 {
			t.Errorf("%q answered %d", bad, code)
		}
	}
	reads.err = errors.New("synthetic failure")
	if code, body, _ := get("/v1/community/goal?state=MT&municipality_code=5103403"); code != 503 || strings.Contains(body["error"].(map[string]any)["message"].(string), "synthetic") {
		t.Fatalf("failure %d %v", code, body)
	}
}

func TestMissionsTakeOnePlace_COIN22(t *testing.T) {
	const city, position = "state=MT&municipality_code=5103403", "lat=-15.601&lon=-56.097"
	get := missionServer(&fakeMissions{}, nil)
	for _, bad := range []string{"", city + "&" + position, city + "&radius_m=500", "radius_m=500", "lat=-15.6", "lon=-56", "lat=x&lon=1", "lat=NaN&lon=1", "lat=91&lon=0", "lat=0&lon=181",
		position + "&radius_m=99", position + "&radius_m=15001", position + "&radius_m=x", position + "&limit=0", position + "&limit=51", city + "&limit=51", city + "&limit=x",
		"state=MT", "municipality_code=5103403", city + "&cursor=forged", position + "&cursor=forged"} {
		if code, body, _ := get("/v1/community/missions?" + bad); code != 400 {
			t.Errorf("%q answered %d %v", bad, code, body)
		} else if strings.Contains(body["error"].(map[string]any)["message"].(string), "15.6") {
			t.Errorf("%q repeats the position", bad)
		}
	}
}

func TestMissionsCursorAndAmount_COIN22(t *testing.T) {
	const id = "d6c74c23-63db-4c24-a2e5-408cb23bad26"
	twenty := 20
	reads := &fakeMissions{next: application.NearbyMissionKey(750.25, id)}
	get := missionServer(reads, &twenty)
	const path = "/v1/community/missions?lat=-15.601&lon=-56.097&limit=1"
	code, body, head := get(path)
	if code != 200 || body["coins"] != 20.0 || head.Get("Cache-Control") != "no-store" || len(body["items"].([]any)) != 0 {
		t.Fatalf("%d %v", code, body)
	}
	cursor, _ := body["next_cursor"].(string)
	if code, _, _ := get(path + "&cursor=" + cursor); code != 200 || reads.nearby[1].AfterDistance != 750.25 || reads.nearby[1].AfterID != id {
		t.Fatalf("second page %d %+v", code, reads.nearby)
	}
	// A cursor belongs to its own search.
	for _, other := range []string{"lat=-15.602&lon=-56.097&limit=1", "lat=-15.601&lon=-56.097&limit=2", "state=MT&municipality_code=5103403&limit=1"} {
		if code, _, _ := get("/v1/community/missions?" + other + "&cursor=" + cursor); code != 400 {
			t.Errorf("%s took the cursor: %d", other, code)
		}
	}
	reads.next = ""
	off := missionServer(reads, nil)
	if code, body, _ := off("/v1/community/missions?state=MT&municipality_code=5103403"); code != 200 || body["coins"] != nil || body["next_cursor"] != nil {
		t.Fatalf("program off: %d %v", code, body)
	}
	reads.err = errors.New("synthetic failure")
	if code, _, _ := off("/v1/community/missions?state=MT&municipality_code=5103403"); code != 503 {
		t.Fatalf("failure answered %d", code)
	}
}
