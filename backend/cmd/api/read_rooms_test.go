package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// roomless names every GET route that no room bounds, with the reason. A new
// anonymous read must get a room or an entry here.
var roomless = map[string]string{
	"/health/live":  "health is never refused",
	"/health/ready": "health is never refused, own connections",

	"/v1/forum/posts/{post_id}/stream": "own limits per client, post and process",
	"/v1/helpdesk/content/{file_id}":   "signed address, own transfer places",

	"/v1/contributors/me/observations":  "signed owner read",
	"/v1/observations/{observation_id}": "signed owner read",
	"/v1/privacy/training-consent":      "signed owner read",
	"/v1/uploads/{upload_id}":           "signed owner read",
	"/v1/premium/ad-rewards/verify":     "signed provider callback",

	"/v1/market/pro/catalog":        "held in memory",
	"/v1/market/fleet/{area}":       "held in memory",
	"/v1/premium/catalog":           "held in memory",
	"/v1/privacy/training-terms":    "held in memory",
	"/v1/public/openapi.json":       "held in memory",
	"/v1/road-costs/cities":         "held in memory",
	"/v1/road-costs/energy":         "held in memory",
	"/v1/road-costs/freight-floor":  "held in memory",
	"/v1/road-costs/motor-oils":     "held in memory",
	"/v1/road-costs/operators":      "held in memory",
	"/v1/road-costs/road-graph":     "held in memory",
	"/v1/road-costs/tolls":          "held in memory",
	"/v1/road-costs/vehicles":       "held in memory",
	"/v1/road-costs/weather-alerts": "held in memory, one refresh at a time",
}

// composedAPI runs check on the complete router of a development process with
// Empresas and the given extra settings.
func composedAPI(t *testing.T, extra map[string]string, check func(chi.Router)) {
	t.Helper()
	t.Setenv("ANPFUEL_CURSOR_SECRET", strings.Repeat("x", 32))
	for _, settings := range []map[string]string{{"ANPFUEL_ENV": "development", "ANPFUEL_DATABASE_URL": "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable",
		"ANPFUEL_CANONICAL_HOST": "company.example.invalid", "ANPFUEL_ENTERPRISE_ENABLED": "true", "ANPFUEL_FORUM_ENABLED": "true", "ANPFUEL_MAIL_MODE": "off", "ANPFUEL_METRICS_ADDR": ""}, extra} {
		for key, value := range settings {
			t.Setenv(key, value)
		}
	}
	stopped := errors.New("composed")
	if err := runWithRouterCheck(func(router chi.Router) error { check(router); return stopped }); !errors.Is(err, stopped) {
		t.Fatal("the router was not composed", err)
	}
}

// productionRoutes lists the methods and patterns of the composed router. Test
// billing is configured because only it mounts the Fiscal webhook.
func productionRoutes(t *testing.T) [][2]string {
	t.Helper()
	var routes [][2]string
	composedAPI(t, fiscalTestBilling(), func(router chi.Router) {
		if err := chi.Walk(router, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			routes = append(routes, [2]string{method, pattern})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if len(routes) < 100 {
		t.Fatalf("composed only %d routes", len(routes))
	}
	return routes
}

func TestEveryAnonymousReadHasARoomOrAReason(t *testing.T) {
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	seen := map[string]bool{}
	for _, route := range productionRoutes(t) {
		method, pattern := route[0], route[1]
		room := readRoom(httptest.NewRequest(method, parameter.ReplaceAllString(pattern, "c0000000-0000-4000-8000-000000000001"), nil))
		if method != http.MethodGet {
			if room != "" {
				t.Errorf("%s %s can be refused because of anonymous reads", method, pattern)
			}
			continue
		}
		_, exempt := roomless[pattern]
		seen[pattern] = true
		if exempt == (room != "") {
			t.Errorf("GET %s: room %q, exempt %v", pattern, room, exempt)
		}
		if room != "" && readRooms[room] == 0 {
			t.Errorf("GET %s names the unknown room %q", pattern, room)
		}
	}
	for pattern := range roomless {
		if !seen[pattern] {
			t.Errorf("%s is exempt but not routed", pattern)
		}
	}
}

func TestStationScreensAndSignedRequestsKeepTheirConnections(t *testing.T) {
	for _, path := range []string{"/v1/stations", "/v1/stations/x", "/v1/stations/x/prices"} {
		if got := readRoom(httptest.NewRequest(http.MethodGet, path, nil)); got != roomStations {
			t.Errorf("%s is in room %q", path, got)
		}
	}
	for path, room := range map[string]string{"/v1/stations/nearby": roomNearby, "/v1/prices/ranking": roomReference, "/v1/public/fuel-prices": roomReference, "/v1/charging/observations/history": roomReference, "/v1/road-costs/trip": roomRoutes, "/v1/road-costs/freight": roomRoutes, "/v1/community/drivers/x/photo": roomPhotos,
		"/v1/observations/x/helpfulness": roomCommunity, "/v1/community/goal": roomCommunity, "/v1/community/missions": roomCommunity, "/v1/community/drivers/monthly": roomCommunity,
		"/v1/map/packages/x": roomMaps, "/v1/map/regions/x/manifest": roomMaps, "/v1/map/assertions": roomReference,
		"/v1/stations/x/guardian": roomStations, "/v1/observations/x": "", "/v1/revendas/proposals/x": roomReference} {
		if got := readRoom(httptest.NewRequest(http.MethodGet, path, nil)); got != room {
			t.Errorf("%s is in room %q, want %q", path, got, room)
		}
		if room != "" && readRooms[room] == 0 {
			t.Errorf("room %q has no size", room)
		}
	}
	held := readRooms[roomStations] + readRooms[roomNearby] + readRooms[roomCommunity] + readRooms[roomReference]
	if free := int(database.RequestOptions().MaxConns) - held; free < 2 {
		t.Fatalf("anonymous reads leave %d connections for signed requests", free)
	}
}

func TestOnlyFileTransfersKeepTheLongDeadline(t *testing.T) {
	deadline := transferDeadline(config.Config{Env: config.EnvStaging, CanonicalHost: config.OwnedHost, R2: &config.R2Config{Bucket: "abastevo-dev-photos"}})
	for target, want := range map[string]time.Duration{
		"PUT /v1/uploads/x/bytes": 30 * time.Second, "PUT /abastevo-dev-photos/q/x": 30 * time.Second, "GET /abastevo-dev-photos/driver-photos/x.jpg": 30 * time.Second,
		"POST /v1/community/drivers/me/photo": 30 * time.Second, "POST /v1/profile/claims/x/proof": 30 * time.Second, "POST /v1/orgs/x/documents/y/content/upload": 30 * time.Second,
		"PUT /v1/helpdesk/files/x/parts/0": 45 * time.Second,
		// Twenty mebibytes at 64 KiB a second, and a minute.
		"GET /v1/helpdesk/content/x": 380 * time.Second, "GET /v1/admin/helpdesk/files/x/content": 380 * time.Second,
		"GET /v1/stations": 0, "POST /v1/observations": 0, "GET /v1/uploads/x": 0, "POST /v1/community/drivers/me": 0,
		"POST /v1/helpdesk/files": 0, "POST /v1/helpdesk/reports": 0, "GET /v1/admin/helpdesk/reports": 0,
	} {
		method, path, _ := strings.Cut(target, " ")
		if got := deadline(httptest.NewRequest(method, path, nil)); got != want {
			t.Errorf("%s: %v, want %v", target, got, want)
		}
	}
	if got := transferDeadline(config.Config{})(httptest.NewRequest(http.MethodGet, "/abastevo-dev-photos/x", nil)); got != 0 {
		t.Errorf("a path without a relay keeps %v", got)
	}
}
