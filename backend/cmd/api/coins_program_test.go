package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	coinsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	directorydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/domain"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// The production router mounts exactly the owner routes of the contract. This
// composition has no database, so the session of a correct request cannot be
// checked: that is an outage and must not look like a refused session. The
// process test proves the 401 with a real database.
func TestCoinsRoutesAreComposedDocumentedAndPrivate(t *testing.T) {
	appleCompositionEnv(t, map[string]string{
		"ANPFUEL_GOOGLE_NATIVE_AUDIENCE":    "",
		"ANPFUEL_GOOGLE_AUTHORIZED_PARTIES": "",
	})
	spec, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "..", "contracts", "openapi", "v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const session = `"family_id":"11111111-1111-4111-8111-111111111111","access_token":"synthetic"`
	const id = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	bodies := map[string]string{
		"/v1/coins/wallet": `{` + session + `}`, "/v1/coins/ledger": `{` + session + `,"limit":10}`,
		"/v1/coins/join":  `{` + session + `,"installation_id":"` + id + `","terms_version":"coins-terms-v1"}`,
		"/v1/coins/leave": `{` + session + `}`, "/v1/coins/settings": `{` + session + `,"show_guardian":true}`,
		"/v1/coins/redeem": `{` + session + `,"operation_id":"` + id + `","offer":"premium-7d"}`,
	}
	stopped := errors.New("coins route composition checkpoint")
	err = runWithRouterCheck(func(router chi.Router) error {
		seen := map[string]bool{}
		if err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if strings.HasPrefix(path, "/v1/coins/") {
				if method != http.MethodPost || bodies[path] == "" || seen[path] {
					t.Errorf("unexpected coins route %s %s", method, path)
				}
				seen[path] = true
			}
			return nil
		}); err != nil {
			return err
		}
		for path, body := range bodies {
			item := spec.Paths.Find(path)
			if !seen[path] || item == nil || item.Post == nil {
				t.Errorf("POST %s: mounted %v, documented %v", path, seen[path], item != nil)
				continue
			}
			for body, want := range map[string]int{`{}`: http.StatusBadRequest, body: http.StatusServiceUnavailable} {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != want || item.Post.Responses.Status(want) == nil || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"coins.`) {
					t.Errorf("%s %s returned %d %s, want documented %d", path, body, rec.Code, rec.Body, want)
				}
			}
		}
		return stopped
	})
	if !errors.Is(err, stopped) {
		t.Fatalf("check the production composition: %v", err)
	}
}

// presenceStore knows one joined contributor.
type presenceStore struct {
	coinsapp.Store
	err error
}

func (s presenceStore) Joined(context.Context, string) (bool, error) { return s.err == nil, s.err }

// B-BR-COIN-03: the directory distance becomes a band, a missing pin is
// NO_PIN, a failure is never NEAR and the log names nothing about the driver.
func TestCoinsPresenceComposition(t *testing.T) {
	check := communityapp.PresenceCheck{
		ContributorID: "11111111-1111-4111-8111-111111111111", StationID: "22222222-2222-4222-8222-222222222222",
		Verified: true, Latitude: -15.601, Longitude: -56.102, AccuracyM: 12,
	}
	broken := errors.New("station 22222222 at -15.601")
	for name, c := range map[string]struct {
		meters   float64
		distance error
		store    error
		want     string
		logged   bool
	}{
		"near":             {meters: 30, want: "NEAR"},
		"far":              {meters: 900, want: "FAR"},
		"no pin":           {distance: directorydomain.ErrUnknownStation, want: "NO_PIN"},
		"distance fails":   {distance: broken, want: "UNKNOWN", logged: true},
		"membership fails": {store: broken, want: "", logged: true},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			logger, err := telemetry.New(&out, "info", telemetry.RoleAPI)
			if err != nil {
				t.Fatal(err)
			}
			service := newCoins(nil, nil, true, func(_ context.Context, station string, lon, lat float64) (float64, error) {
				if station != check.StationID || lon != check.Longitude || lat != check.Latitude {
					t.Errorf("measured %s %v %v", station, lon, lat)
				}
				return c.meters, c.distance
			})
			if _, ok := service.Store.(*coinsadapters.Store); !ok || service.TermsVersion != coinsdomain.CurrentTermsVersion {
				t.Fatalf("composition: %+v", service)
			}
			service.Store = presenceStore{err: c.store}
			if got := coinsPresence(service, logger)(context.Background(), check); got != c.want {
				t.Fatalf("band %q want %q", got, c.want)
			}
			if (out.Len() > 0) != c.logged || strings.Contains(out.String(), "15.601") || strings.Contains(out.String(), "22222222") || strings.Contains(out.String(), "11111111") {
				t.Fatalf("log: %s", out.String())
			}
		})
	}
}

// An outage of a proof is not a refusal: the app keeps the driver signed in.
func TestCoinsProofErrors(t *testing.T) {
	if err := coinsProofError(nil); err != nil {
		t.Fatal(err)
	}
	if err := coinsProofError(subscriptiondomain.ErrUnauthorized); !errors.Is(err, coinsdomain.ErrUnauthorized) {
		t.Fatal(err)
	}
	for _, outage := range []error{subscriptiondomain.ErrUnavailable, errors.New("other")} {
		if err := coinsProofError(outage); !errors.Is(err, coinsdomain.ErrUnavailable) || errors.Is(err, coinsdomain.ErrUnauthorized) {
			t.Fatal(outage, err)
		}
	}
}
