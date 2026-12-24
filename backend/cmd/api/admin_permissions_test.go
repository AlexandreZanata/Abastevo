package main

import (
	"encoding/base64"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// B-BR-BO-01: every admin route the server mounts names its permission, the
// table names no route that does not exist, and the contract documents each.
// The two exceptions open a session and therefore have none yet.
func TestEveryAdminRouteNamesItsPermission(t *testing.T) {
	setInventoryEnvironment(t)
	t.Setenv("ANPFUEL_ADMIN_KEY_SHA256", strings.Repeat("ab", 32))
	t.Setenv("ANPFUEL_ADMIN_ORIGIN", "https://admin.example.invalid")
	t.Setenv("ANPFUEL_FORUM_ENABLED", "true")
	t.Setenv("ANPFUEL_ADMIN_TOTP_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	open := map[string]bool{"POST /v1/admin/session": true, "POST /v1/admin/team/accept": true}
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "..", "contracts", "openapi", "v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	stopped := errors.New("checked")
	seen := map[string]bool{}
	err = runWithRouterCheck(func(router chi.Router) error {
		return errors.Join(stopped, chi.Walk(router, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if !strings.HasPrefix(pattern, "/v1/admin") {
				return nil
			}
			route := method + " " + pattern
			seen[route] = true
			if _, named := admindomain.RoutePermission(method, pattern); named == open[route] {
				t.Errorf("%s: named %v", route, named)
			}
			// The editorial routes are older than this rule and stay in ROADMAP.
			if item := document.Paths.Value(pattern); !strings.HasPrefix(pattern, "/v1/admin/forum/") && (item == nil || item.GetOperation(method) == nil) {
				t.Errorf("%s is not in the contract", route)
			}
			return nil
		}))
	})
	if !errors.Is(err, stopped) {
		t.Fatal(err)
	}
	for _, route := range admindomain.Routes() {
		if !seen[route] {
			t.Errorf("%s has a permission but no handler", route)
		}
	}
	if len(seen) < 60 {
		t.Fatalf("only %d admin routes were composed", len(seen))
	}
}
