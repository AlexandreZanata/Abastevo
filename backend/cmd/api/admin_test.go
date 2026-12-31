package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/go-chi/chi/v5"
)

// TestAdminRoutes_ADM01_UnconfiguredReturns404 is S1.
func TestAdminRoutes_ADM01_UnconfiguredReturns404(t *testing.T) {
	router := chi.NewRouter()
	if registerAdminRoutes(router, config.Config{}, nil, nil) {
		t.Fatal("admin routes mounted without a key hash")
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/v1/admin/session"},
		{http.MethodGet, "/v1/admin/session"},
		{http.MethodDelete, "/v1/admin/session"},
		{http.MethodPost, "/v1/admin/sessions/revoke-all"},
		{http.MethodGet, "/v1/admin/accounts"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s %s status=%d", tc.method, tc.path, w.Code)
		}
	}
}

// TestAdminRoutes_ADM08_ClosedWithoutNetworksOutsideDevelopment: an empty list
// of networks closes the panel outside development. Every network is a choice
// that the list has to state.
func TestAdminRoutes_ADM08_ClosedWithoutNetworksOutsideDevelopment(t *testing.T) {
	one := []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}
	every := []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}
	for _, tc := range []struct {
		name     string
		env      config.Environment
		networks []netip.Prefix
		peer     string
		open     bool
	}{
		{"development without networks", config.EnvDevelopment, nil, "192.0.2.1:1", true},
		{"staging without networks", config.EnvStaging, nil, "192.0.2.1:1", false},
		{"production without networks", config.EnvProduction, nil, "192.0.2.1:1", false},
		{"no environment", "", nil, "192.0.2.1:1", false},
		{"inside the network", config.EnvProduction, one, "203.0.113.9:1", true},
		{"outside the network", config.EnvProduction, one, "192.0.2.1:1", false},
		{"every network, IPv4", config.EnvStaging, every, "192.0.2.1:1", true},
		{"every network, IPv6", config.EnvStaging, every, "[2001:db8::1]:1", true},
	} {
		for _, key := range [][]byte{nil, make([]byte, 32)} { // second factor off and on
			router := chi.NewRouter()
			registerAdminRoutes(router, config.Config{
				Env: tc.env, AdminKeyHashes: []string{strings.Repeat("ab", 32)}, AdminOrigin: "https://admin.example.invalid",
				AdminAllowedCIDRs: tc.networks, AdminTOTPKey: key,
			}, nil, nil)
			for _, route := range [][2]string{{"POST", "/v1/admin/session"}, {"POST", "/v1/admin/team/accept"}, {"GET", "/v1/admin/accounts"}} {
				req := httptest.NewRequest(route[0], route[1], nil)
				req.RemoteAddr = tc.peer
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if (w.Code != http.StatusNotFound) != tc.open {
					t.Errorf("%s: %s %s answers %d", tc.name, route[0], route[1], w.Code)
				}
			}
		}
	}
}

// TestAdminStart_ADM08_NamesTheMissingNetworks composes the whole server: it
// starts without the panel, and one error line names the variable to set.
func TestAdminStart_ADM08_NamesTheMissingNetworks(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name, env, key, networks string
		open                     bool
		lines                    int
	}{
		{"staging without networks", "staging", hash, "", false, 1},
		{"production with separators only", "production", hash, " , ", false, 1},
		{"every network", "staging", hash, "0.0.0.0/0,::/0", true, 0},
		{"no key", "staging", "", "", false, 0},
		{"development", "development", hash, "", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setInventoryEnvironment(t)
			for key, value := range map[string]string{
				"ANPFUEL_ENV": tc.env, "ANPFUEL_CANONICAL_HOST": "api.example.org", "ANPFUEL_ENTERPRISE_ENABLED": "false",
				"ANPFUEL_CURSOR_SECRET": strings.Repeat("synthetic", 8), "ANPFUEL_ADMIN_KEY_SHA256": tc.key,
				"ANPFUEL_ADMIN_ORIGIN": "https://admin.example.org", "ANPFUEL_ADMIN_ALLOWED_CIDRS": tc.networks,
			} {
				t.Setenv(key, value)
			}
			log, err := os.Create(filepath.Join(t.TempDir(), "start.log"))
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			stdout := os.Stdout
			os.Stdout = log
			defer func() { os.Stdout = stdout }()

			stopped := errors.New("composed")
			err = runWithRouterCheck(func(router chi.Router) error {
				for path, open := range map[string]bool{"/v1/admin/session": tc.open, "/v1/admin/usage": tc.open, "/health/live": true} {
					req := httptest.NewRequest(http.MethodGet, path, nil)
					req.RemoteAddr = "192.0.2.1:1"
					w := httptest.NewRecorder()
					router.ServeHTTP(w, req)
					if (w.Code != http.StatusNotFound) != open {
						t.Errorf("%s answers %d", path, w.Code)
					}
				}
				return stopped
			})
			if !errors.Is(err, stopped) {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(log.Name())
			if err != nil {
				t.Fatal(err)
			}
			lines := 0
			for line := range strings.Lines(string(raw)) {
				var record struct{ Level, Code, Variable string }
				if json.Unmarshal([]byte(line), &record) != nil || record.Code != "admin.networks-missing" {
					continue
				}
				lines++
				if record.Level != "ERROR" || record.Variable != "ANPFUEL_ADMIN_ALLOWED_CIDRS" || strings.Contains(line, hash) {
					t.Errorf("start line %s", line)
				}
			}
			if lines != tc.lines {
				t.Errorf("%d lines about the networks, want %d", lines, tc.lines)
			}
		})
	}
}

// TestAdminFailedRecord: the log gets the class of the failure with the route
// and the request, in the shape that docs/operations/monitoring.md lists.
func TestAdminFailedRecord(t *testing.T) {
	var out bytes.Buffer
	logger, err := telemetry.New(&out, "info", telemetry.RoleAPI)
	if err != nil {
		t.Fatal(err)
	}
	adminFailed(logger)(telemetry.ContextWithRequest(t.Context(), "synthetic-request"), adminhttp.Failure{Method: "GET", Route: "/v1/admin/audit", Cause: "42501"})
	var record map[string]any
	if err := json.Unmarshal(out.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{
		"level": "WARN", "code": "admin.failed", "method": "GET", "route": "/v1/admin/audit", "cause": "42501", "request_id": "synthetic-request",
	} {
		if record[field] != want {
			t.Errorf("%s=%v, want %s", field, record[field], want)
		}
	}
}
