package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	rep "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain/representation"
)

// BO-37 governs personal requests. Neither that switch nor the enterprise
// switch is an exception to the organization representation freeze.
func TestOrganizationRepresentationStaysOutOfServingComposition(t *testing.T) {
	if _, err := (app.OrganizationClaims{}).Execute(t.Context(), "synthetic", rep.Command{Action: "open"}); !errors.Is(err, app.ErrRepresentationUnavailable) {
		t.Fatal("unconfigured service did not fail closed", err)
	}
	for _, personal := range []string{"false", "true"} {
		t.Run("personal="+personal, func(t *testing.T) {
			for key, value := range map[string]string{
				"ANPFUEL_ENV": "development", "ANPFUEL_DATABASE_URL": "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable",
				"ANPFUEL_CANONICAL_HOST": "company.example.invalid", "ANPFUEL_ENTERPRISE_ENABLED": "true", "ANPFUEL_CURSOR_SECRET": strings.Repeat("x", 32),
				"ANPFUEL_FORUM_ENABLED": "false", "ANPFUEL_MAIL_MODE": "off", "ANPFUEL_METRICS_ADDR": "", "ANPFUEL_MAP_DIST_DIR": "", "ANPFUEL_MAP_DIST_PUBLIC_KEYS": "",
				"ANPFUEL_ADMIN_KEY_SHA256": "", "ANPFUEL_ADMIN_KEY_SHA256_NEXT": "", "ANPFUEL_STATION_CLAIMS_ENABLED": personal,
				"ANPFUEL_R2_ENDPOINT": "https://synthetic.r2.cloudflarestorage.com", "ANPFUEL_R2_BUCKET": "synthetic-bucket", "ANPFUEL_R2_ACCESS_KEY_ID": "synthetic-id", "ANPFUEL_R2_SECRET_ACCESS_KEY": strings.Repeat("x", 40),
			} {
				t.Setenv(key, value)
			}
			stop := errors.New("verified composition before serving")
			orgs, accounts := 0, 0
			err := runWithRouterCheck(func(router chi.Router) error {
				if err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
					if strings.HasPrefix(path, "/v1/profile/claims") {
						accounts++
					}
					if strings.HasPrefix(path, "/v1/orgs/") {
						orgs++
						for _, s := range []string{"claim", "representation", "station-authorit", "station-team", "/stations/", "/station-profiles/"} {
							if strings.Contains(path, s) {
								t.Errorf("unexpected organization representation route %s %s", method, path)
							}
						}
					}
					return nil
				}); err != nil {
					return err
				}
				return stop
			})
			if !errors.Is(err, stop) || orgs == 0 || accounts == 0 {
				t.Fatal("missing account or enterprise route inventory", orgs, accounts, err)
			}
		})
	}
}
