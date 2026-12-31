//go:build integration

package main

import (
	"bytes"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/e2e"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// coinsAPI is the real API with the runtime role of production on one
// migrated database with the synthetic stations of the journeys.
type coinsAPI struct {
	owner  *pgxpool.Pool
	stack  *e2e.Stack
	runDSN string
}

func newCoinsAPI(t *testing.T) coinsAPI {
	t.Helper()
	ownerDSN, owner := migratedDatabase(t, "api_coins")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	pool, err := pgxpool.New(t.Context(), ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := (e2e.Operator{Pool: pool}).Seed(t.Context()); err != nil {
		t.Fatal(err)
	}
	stack, err := e2e.NewStack(t.Context(), t.TempDir(), e2e.StackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return coinsAPI{owner: pool, stack: stack, runDSN: login.dsn(t, ownerDSN)}
}

// start runs one more API process on the same database.
func (c coinsAPI) start(t *testing.T, enabled string, env ...string) *e2e.Target {
	t.Helper()
	api, _ := startAPIProcess(t, c.runDSN, append(append(c.stack.Env(), "ANPFUEL_COINS_ENABLED="+enabled), env...)...)
	return &e2e.Target{API: api.base, Stack: c.stack, Operator: e2e.Operator{Pool: c.owner}}
}

func (c coinsAPI) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := c.owner.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

// band reads what the receipt kept: "" stands for no band.
func (c coinsAPI) band(t *testing.T, capture string) (band string) {
	t.Helper()
	if err := c.owner.QueryRow(t.Context(), "SELECT coalesce(presence_band, '') FROM community_photo_captures WHERE id = $1", capture).Scan(&band); err != nil {
		t.Fatal(err)
	}
	return band
}

// threeDays stores a validated price of the account on each of the last three days.
func (c coinsAPI) threeDays(t *testing.T, account, station string) {
	t.Helper()
	// An account gets the name of its prices with the first one.
	c.exec(t, `UPDATE identity_contributors SET attribution_token = 'synthetic-' || id
		WHERE attribution_token IS NULL AND id::text IN (SELECT contributor_id FROM account_contributor_bindings WHERE account_id = $1)`, account)
	c.exec(t, `WITH o AS (
			INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl,
				condition_kind, qualifier_key, received_at, policy_version)
			SELECT gen_random_uuid(), i.attribution_token, 'three-days-' || n, $2, 'GASOLINE_REGULAR', 'L', 5990, 'STANDARD', '', now() - n * interval '1 day', 'test'
			FROM account_contributor_bindings b JOIN identity_contributors i ON i.id::text = b.contributor_id, generate_series(1, 3) n
			WHERE b.account_id = $1 RETURNING id)
		INSERT INTO community_observation_decisions (id, observation_id, sequence, to_state, policy_version)
		SELECT gen_random_uuid(), id, 1, 'VALIDATED', 'test' FROM o`, account, station)
}

// resend repeats a prepared request byte by byte.
func resend(m *e2e.Member, request *http.Request, body []byte) e2e.Answer {
	again := m.Request(request.Method, request.URL.RequestURI(), body)
	again.Header = request.Header.Clone()
	return m.Send(again)
}

func coinsStation(n int) string { return "a0000000-0000-4000-8000-00000000000" + strconv.Itoa(n) }

// location is the evidence of a verified fix at one place.
func location(latitude, longitude float64, change e2e.Body) e2e.Body {
	return e2e.Body{
		"verdict": "VERIFIED", "permission_granted": true, "has_fix": true, "source_info_present": true, "simulated": false, "manual": false,
		"accuracy_m": 10, "clock_skew_s": 0, "captured_at": time.Now().Add(-2 * time.Second).UTC().Format(time.RFC3339), "lat": latitude, "lon": longitude,
	}.With(change)
}

func capture(t *testing.T, m *e2e.Member, id, station string, place any) e2e.Answer {
	t.Helper()
	request := m.Device.Signed(http.MethodPost, "/v1/photo-captures", e2e.Body{"client_capture_id": id, "station_id": station, "location": place})
	request.Header.Set("Idempotency-Key", id)
	return m.Send(request)
}

// TestCoinsRoutesThroughTheComposedAPI covers the owner routes of
// docs/product/community/coins.md with the real proofs, database and role.
func TestCoinsRoutesThroughTheComposedAPI(t *testing.T) {
	c := newCoinsAPI(t)
	target := c.start(t, "true")
	const join, redeem = "/v1/coins/join", "/v1/coins/redeem"
	accept := func(installation string) e2e.Body {
		return e2e.Body{"installation_id": installation, "terms_version": "coins-terms-v1"}
	}

	t.Run("proofs", func(t *testing.T) {
		m, stranger := e2e.NewMember(t, target), e2e.NewMember(t, target)
		phone := accept(e2e.NewID(t))
		wrong := e2e.Body{"family_id": m.Family, "access_token": stranger.Access}
		for _, path := range []string{"/v1/coins/wallet", "/v1/coins/ledger"} {
			if got := m.Post(path, m.Session()).Want(http.StatusOK).Header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("%s: Cache-Control %q", path, got)
			}
			m.Post(path, wrong).Refused(http.StatusUnauthorized, "coins.auth-required")
			m.Post(path, e2e.Body{}).Refused(http.StatusBadRequest, "coins.invalid")
		}
		commands := map[string]e2e.Body{
			join: phone, "/v1/coins/leave": {}, "/v1/coins/settings": {"show_guardian": true},
			redeem: {"operation_id": e2e.NewID(t), "offer": "premium-7d"},
		}
		for _, path := range slices.Sorted(maps.Keys(commands)) {
			body := m.Session().With(commands[path])
			m.Post(path, body).Refused(http.StatusUnauthorized, "coins.auth-required")
			// A valid signature of the phone of another account proves nothing here.
			stranger.Device.SignedPost(path, body).Refused(http.StatusUnauthorized, "coins.auth-required")
			m.Device.SignedPost(path, wrong.With(commands[path])).Refused(http.StatusUnauthorized, "coins.auth-required")
		}
		request := m.Device.Signed(http.MethodPost, join, m.Session().With(phone))
		raw := new(bytes.Buffer)
		if _, err := raw.ReadFrom(request.Body); err != nil {
			t.Fatal(err)
		}
		resend(m, request, raw.Bytes()).Want(http.StatusOK).Is("joined", true)
		resend(m, request, raw.Bytes()).Refused(http.StatusUnauthorized, "coins.auth-required")
		var kept string
		if err := c.owner.QueryRow(t.Context(), "SELECT installation_digest FROM coin_installations WHERE account_id = $1", m.ID).Scan(&kept); err != nil {
			t.Fatal(err)
		}
		if want := coinsdomain.InstallationDigest(phone["installation_id"].(string)); kept != want {
			t.Errorf("the server kept %q, want only the digest (B-BR-COIN-02)", kept)
		}
	})

	t.Run("quota", func(t *testing.T) {
		m, second := e2e.NewMember(t, target), e2e.NewDevice(t, target)
		m.Bind(second).Want(http.StatusOK)
		// Both phones of the account share its thirty commands an hour.
		devices, body := []*e2e.Device{m.Device, second}, m.Session().With(e2e.Body{"show_guardian": true})
		for n := range coinsHourlyCommands {
			devices[n%2].SignedPost("/v1/coins/settings", body).Refused(http.StatusConflict, "coins.not-joined")
		}
		denied := second.SignedPost("/v1/coins/settings", body).Refused(http.StatusTooManyRequests, "coins.quota")
		if seconds, err := strconv.Atoi(denied.Header.Get("Retry-After")); err != nil || seconds < 1 || seconds > 3600 {
			t.Errorf("Retry-After %q", denied.Header.Get("Retry-After"))
		}
		m.Post("/v1/coins/wallet", m.Session()).Want(http.StatusOK)
	})

	t.Run("exchange reasons", func(t *testing.T) {
		m := e2e.NewMember(t, target)
		m.Signed(join, accept(e2e.NewID(t))).Want(http.StatusOK)
		if err := target.Operator.CoinsPast(t.Context(), m.ID, 10); err != nil {
			t.Fatal(err)
		}
		exchange := func() e2e.Answer {
			t.Helper()
			return m.Signed(redeem, e2e.Body{"operation_id": e2e.NewID(t), "offer": "premium-7d"})
		}
		c.exec(t, "UPDATE coin_accounts SET suspended_at = now(), suspended_until = now() + interval '1 day', suspension_reason = 'fraud' WHERE account_id = $1", m.ID)
		exchange().Refused(http.StatusConflict, "coins.suspended")
		c.exec(t, "UPDATE coin_accounts SET suspended_at = NULL, suspended_until = NULL, suspension_reason = NULL WHERE account_id = $1", m.ID)
		first := exchange().Want(http.StatusOK).Is("balance", 100)
		// The Premium of an exchange does not stop the next one: days are added.
		second := exchange().Want(http.StatusOK).Is("balance", 0)
		one, err := time.Parse(time.RFC3339, first.Text("premium_until"))
		if err != nil {
			t.Fatal(err)
		}
		two, err := time.Parse(time.RFC3339, second.Text("premium_until"))
		if err != nil || !two.Equal(one.AddDate(0, 0, 7)) {
			t.Errorf("second exchange until %s, want seven days after %s (B-BR-COIN-16)", two, one)
		}
		exchange().Refused(http.StatusConflict, "coins.insufficient")
	})

	// B-BR-COIN-16: the routes of the bundle accept what the coins bought, also
	// while no store is configured.
	t.Run("without a store", func(t *testing.T) {
		store := []string{"ANPFUEL_DRIVER_ENABLED=true"}
		none := append(slices.Clone(store), "ANPFUEL_PLAY_PACKAGE_NAME=", "ANPFUEL_PLAY_PRODUCTS=", "ANPFUEL_PLAY_SERVICE_ACCOUNT_FILE=",
			"ANPFUEL_PLAY_PUSH_SUBSCRIPTION=", "ANPFUEL_PLAY_PUSH_AUDIENCE=", "ANPFUEL_PLAY_PUSH_SERVICE_ACCOUNT=")
		for name, env := range map[string][]string{"store": store, "no store": none} {
			t.Log(name)
			api := c.start(t, "true", env...)
			m := e2e.NewMember(t, api)
			// The report checks the access first and then this wrong period.
			report := e2e.Body{"vehicle_id": e2e.NewID(t), "timezone": "UTC", "period": "NEVER", "anchor": "2026-10-26", "basis": "ODOMETER"}
			paid := map[string]e2e.Answer{}
			use := func() {
				t.Helper()
				paid["cloud"] = m.Signed("/v1/cloud/devices", e2e.Body{})
				paid["report"] = m.Signed("/v1/driver/reports/build", report)
			}
			m.Signed("/v1/cloud/consent", e2e.Body{"datasets": []string{"vehicles"}, "enabled": true}).Want(http.StatusOK)
			use()
			paid["cloud"].Refused(http.StatusForbidden, "cloud.capability-or-consent-required")
			paid["report"].Refused(http.StatusForbidden, "driver.capability-required")
			m.Signed(join, accept(e2e.NewID(t))).Want(http.StatusOK)
			if err := api.Operator.CoinsPast(t.Context(), m.ID, 5); err != nil {
				t.Fatal(err)
			}
			m.Signed(redeem, e2e.Body{"operation_id": e2e.NewID(t), "offer": "premium-7d"}).Want(http.StatusOK)
			use()
			paid["cloud"].Want(http.StatusOK)
			paid["report"].Refused(http.StatusBadRequest, "driver.invalid")
		}
	})

	// B-BR-COIN-25: the session alone opens the own place, and no other one.
	t.Run("standing", func(t *testing.T) {
		m, stranger := e2e.NewMember(t, target), e2e.NewMember(t, target)
		const path = "/v1/community/drivers/standing"
		city := e2e.Body{"state": "MT", "municipality_code": "5103403"}
		answer := m.Post(path, m.Session().With(city)).Want(http.StatusOK).
			Is("city.place", nil, "city.visits", 0, "brazil.place", nil, "brazil.visits_above", nil, "guardian_of", []any{})
		if got := answer.Header.Get("Cache-Control"); got != "private, no-store" {
			t.Errorf("Cache-Control %q", got)
		}
		m.Post(path, city).Refused(http.StatusUnauthorized, "driver-profile.unauthorized")
		m.Post(path, city.With(e2e.Body{"family_id": m.Family, "access_token": stranger.Access})).Refused(http.StatusUnauthorized, "driver-profile.unauthorized")
		m.Post(path, m.Session()).Refused(http.StatusBadRequest, "driver-profile.invalid")
	})

	// B-BR-COIN-19: the same data behind an API with the program off.
	t.Run("off", func(t *testing.T) {
		on, off := target, c.start(t, "false")
		m := e2e.NewMember(t, on)
		m.Signed(join, accept(e2e.NewID(t))).Want(http.StatusOK)
		if err := on.Operator.CoinsPast(t.Context(), m.ID, 5); err != nil {
			t.Fatal(err)
		}
		// The same person and phone, on the other API.
		signed := func(path string, body e2e.Body) e2e.Answer {
			t.Helper()
			request := m.Device.Signed(http.MethodPost, path, m.Session().With(body))
			raw := new(bytes.Buffer)
			if _, err := raw.ReadFrom(request.Body); err != nil {
				t.Fatal(err)
			}
			other := e2e.NewClient(t, off).Request(http.MethodPost, path, raw.Bytes())
			other.Header = request.Header.Clone()
			return m.Send(other)
		}
		reader := e2e.NewClient(t, off)
		// The missions say the amount only while the program is on (B-BR-COIN-22).
		const missions = "/v1/community/missions?state=MT&municipality_code=5103403"
		e2e.NewClient(t, on).Get(missions).Want(http.StatusOK).Is("coins", coinsdomain.CoinsStaleStation)
		reader.Get(missions).Want(http.StatusOK).Is("coins", nil)
		reader.Post("/v1/coins/wallet", m.Session()).Want(http.StatusOK).Is("enabled", false, "balance", 100)
		reader.Post("/v1/coins/ledger", m.Session()).Want(http.StatusOK).Is("items.0.balance_after", 100)
		reader.Post("/v1/community/drivers/standing", m.Session().With(e2e.Body{"state": "MT", "municipality_code": "5103403"})).Want(http.StatusOK).Is("city.visits", 0)
		// B-BR-COIN-24: a title that is public shows only while the program is on.
		m.Signed("/v1/coins/settings", e2e.Body{"show_guardian": true}).Want(http.StatusOK)
		c.threeDays(t, m.ID, coinsStation(1))
		title := "/v1/stations/" + coinsStation(1) + "/guardian"
		e2e.NewClient(t, on).Get(title).Want(http.StatusOK).Is("guardian.days", 3)
		reader.Get(title).Want(http.StatusOK).Is("guardian", nil)
		signed(join, accept(e2e.NewID(t))).Refused(http.StatusServiceUnavailable, "coins.off")
		signed(redeem, e2e.Body{"operation_id": e2e.NewID(t), "offer": "premium-7d"}).Refused(http.StatusServiceUnavailable, "coins.off")
		signed("/v1/coins/leave", e2e.Body{}).Want(http.StatusOK).Is("joined", false)

		joined := e2e.NewMember(t, off)
		c.exec(t, "INSERT INTO coin_accounts (account_id, terms_version, terms_accepted_at, joined_at, updated_at) VALUES ($1, 'coins-terms-v1', now(), now(), now())", joined.ID)
		id := e2e.NewID(t)
		if got := capture(t, joined, id, coinsStation(1), location(-15.60, -56.10, nil)).Want(http.StatusCreated).Text("capture_id"); c.band(t, got) != "" {
			t.Error("a band was stored with the program off")
		}
	})
}

// TestPhotoReceiptKeepsOnlyABand proves B-BR-COIN-03 at the real route: what
// is stored for each fix and pin, and that nobody sees it in the answer.
func TestPhotoReceiptKeepsOnlyABand(t *testing.T) {
	c := newCoinsAPI(t)
	target := c.start(t, "true")
	driver, visitor := e2e.NewMember(t, target), e2e.NewMember(t, target)
	driver.Signed("/v1/coins/join", e2e.Body{"installation_id": e2e.NewID(t), "terms_version": "coins-terms-v1"}).Want(http.StatusOK)
	// The proximity evidence of a price needs a reviewed pin; the band does not.
	c.exec(t, "UPDATE directory_stations SET current_quality = 'osm-mapped' WHERE id = $1", coinsStation(2))

	for _, test := range []struct {
		name    string
		member  *e2e.Member
		station int
		place   any
		want    string
	}{
		{"at the pin", driver, 1, location(-15.60, -56.10, nil), "NEAR"},
		{"at a pin that nobody reviewed", driver, 2, location(-15.59, -56.10, nil), "NEAR"},
		{"one kilometre away", driver, 1, location(-15.59, -56.10, nil), "FAR"},
		{"station without a pin", driver, 8, location(-23.55, -46.63, nil), "NO_PIN"},
		{"simulated", driver, 1, location(-15.60, -56.10, e2e.Body{"simulated": true, "verdict": "SIMULATED"}), "UNKNOWN"},
		{"no location", driver, 1, nil, ""},
		{"did not join", visitor, 1, location(-15.60, -56.10, nil), ""},
	} {
		// The members report to this test, so the cases are not subtests.
		id := e2e.NewID(t)
		first := capture(t, test.member, id, coinsStation(test.station), test.place).Want(http.StatusCreated)
		if got := c.band(t, first.Text("capture_id")); got != test.want {
			t.Errorf("%s: band %q, want %q", test.name, got, test.want)
		}
		for _, name := range []string{"presence", "presence_band", "location"} {
			if first.Has(name) {
				t.Errorf("%s: the receipt answers %q", test.name, name)
			}
		}
		if again := capture(t, test.member, id, coinsStation(test.station), test.place).Want(http.StatusCreated); !bytes.Equal(again.Raw, first.Raw) {
			t.Errorf("%s: replay changed the bytes:\n%s\n%s", test.name, first.Raw, again.Raw)
		}
	}
	// A simulated fix that claims to be verified never reaches the band.
	capture(t, driver, e2e.NewID(t), coinsStation(1), location(-15.60, -56.10, e2e.Body{"simulated": true})).Refused(http.StatusBadRequest, "community.location-forged")
	var columns int
	if err := c.owner.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_name IN ('community_photo_captures', 'coin_visits', 'coin_accounts')
		AND column_name ~ '(lat|lon|distance|accuracy|point|geog)'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if columns != 0 {
		t.Errorf("%d columns could keep a position", columns)
	}
}
