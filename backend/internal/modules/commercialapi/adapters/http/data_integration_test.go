//go:build integration

package http

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	adminstore "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const everything = 1 << 20

// dataAPI is the customer route tree on a real PostGIS, asked with a real key.
type dataAPI struct {
	*testing.T
	pool   *pgxpool.Pool
	reader *adapters.DataReader
	router chi.Router
	doc    *openapi3.T
	bearer string
	now    time.Time
}

// uid is a stable version 4 shaped UUID, in an order unrelated to n.
func uid(kind string, n int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s-%d", kind, n))
	sum[6], sum[8] = sum[6]&0x0f|0x40, sum[8]&0x3f|0x80
	h := hex.EncodeToString(sum[:16])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func testDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	raw := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("disposable loopback PostGIS URL required")
	}
	admin, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatalf("connect disposable db: %v", err)
	}
	name := fmt.Sprintf("commercial_data_test_%d", time.Now().UnixNano())
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer admin.Close(c)
		_, _ = admin.Exec(c, "DROP DATABASE "+ident+" WITH (FORCE)")
	})
	u.Path = "/" + name
	if _, err := migratetest.Apply(ctx, u.String(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newDataAPI(t *testing.T, plan string) *dataAPI {
	t.Helper()
	ctx := t.Context()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../../../contracts/openapi/commercial-v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	a := &dataAPI{T: t, pool: testDatabase(t), doc: doc, now: time.Date(2026, 12, 22, 15, 0, 0, 250_000_000, time.UTC)}
	clock := func() time.Time { return a.now }
	verifier, err := domain.NewKeyVerifier([]byte("0123456789abcdef0123456789abcdef"), nil)
	if err != nil {
		t.Fatal(err)
	}
	store := &adapters.Store{Pool: a.pool, Verifier: verifier, AuthCache: adapters.NewAuthCache(16, 20*time.Second, clock), Now: clock}
	a.reader = &adapters.DataReader{Pool: a.pool, Cache: adapters.NewResponseCache(4096, 32<<20, 2*time.Minute, clock), Now: clock}
	a.router = chi.NewRouter()
	DataHandler{Store: store, Reader: a.reader, CursorSecret: []byte("fedcba9876543210fedcba9876543210"), Now: clock}.RegisterRoutes(a.router)

	account := uid("account", 1)
	a.exec(`INSERT INTO accounts (id, alias, status) VALUES ($1, 'dev-data', 'active')`, account)
	ws, err := store.CreateWorkspace(ctx, account, "Frota Dados", "", "fleet", domain.TermsVersion, domain.TermsDigest())
	if err != nil {
		t.Fatal(err)
	}
	if err := adapters.OpsGrantPilot(ctx, a.pool, ws.ID, plan, a.now.AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, a.bearer, err = store.IssueKey(ctx, ws.ID, "Data", domain.DefaultScopes(), nil, a.now.AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *dataAPI) exec(sql string, args ...any) {
	a.Helper()
	if _, err := a.pool.Exec(a.Context(), sql, args...); err != nil {
		a.Fatalf("%s: %v", sql, err)
	}
}

// get asks one second after the previous request, as a client that works on
// each page does, and holds every 200 against the published contract.
func (a *dataAPI) get(path string) (int, map[string]any) {
	a.Helper()
	a.now = a.now.Add(time.Second)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+a.bearer)
	rec := httptest.NewRecorder()
	a.router.ServeHTTP(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		a.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	route := chi.NewRouteContext()
	if !a.router.Match(route, http.MethodGet, req.URL.Path) {
		a.Fatalf("no route for %s", path)
	}
	answer := a.doc.Paths.Value(route.RoutePattern()).Get.Responses.Status(rec.Code)
	if answer == nil {
		a.Fatalf("%s: undocumented status %d", path, rec.Code)
	}
	schema := answer.Value.Content.Get("application/json").Schema.Value
	uuidFormat := openapi3.NewRegexpFormatValidator(openapi3.FormatOfStringForUUIDOfRFC4122)
	if err := schema.VisitJSON(body, openapi3.EnableFormatValidation(), openapi3.WithStringFormatValidator("uuid", uuidFormat), openapi3.MultiErrors()); err != nil {
		a.Fatalf("%s: answer outside the contract: %v", path, err)
	}
	if extra := undocumented("", schema, body); len(extra) > 0 {
		a.Fatalf("%s: fields missing in the contract: %v", path, extra)
	}
	return rec.Code, body
}

func (a *dataAPI) ok(path string) map[string]any {
	a.Helper()
	code, body := a.get(path)
	if code != http.StatusOK {
		a.Fatalf("%s: %d %v", path, code, body)
	}
	return body
}

// undocumented lists answer fields that the schema does not name.
func undocumented(at string, schema *openapi3.Schema, value any) []string {
	var out []string
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			out = append(out, undocumented(at+"[]", schema.Items.Value, item)...)
		}
	case map[string]any:
		known := map[string]*openapi3.Schema{}
		for _, part := range append(slices.Concat(schema.AllOf, schema.OneOf), &openapi3.SchemaRef{Value: schema}) {
			for name, property := range part.Value.Properties {
				known[name] = property.Value
			}
		}
		if len(known) == 0 {
			return nil // A free-form object, such as the source address.
		}
		for name, field := range v {
			if known[name] == nil {
				out = append(out, at+"."+name)
				continue
			}
			out = append(out, undocumented(at+"."+name, known[name], field)...)
		}
	}
	return out
}

// follow reads a list to its last page and returns every row as JSON.
func (a *dataAPI) follow(path string, limit, expected int) []string {
	a.Helper()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	var rows []string
	for cursor, pages := "", 0; ; pages++ {
		if pages > expected/limit+1 {
			a.Fatalf("%s limit %d: still paging after %d pages for %d rows", path, limit, pages, expected)
		}
		page := fmt.Sprintf("%s%slimit=%d", path, sep, limit)
		if cursor != "" {
			page += "&cursor=" + cursor
		}
		body := a.ok(page)
		for _, item := range body["items"].([]any) {
			rows = append(rows, encoded(a.T, item))
		}
		if cursor = body["next_cursor"].(string); cursor == "" {
			return rows
		}
	}
}

func encoded(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var plain any
	if err := json.Unmarshal(raw, &plain); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(plain) // Sorted keys, whatever the source type.
	return string(raw)
}

// everyPage compares each page size with one full read: same rows, same
// order, so no repeat and no gap.
func everyPage[T any](a *dataAPI, path string, full []T, atLeast int) {
	a.Helper()
	if len(full) < atLeast {
		a.Fatalf("%s: the fixture gives only %d rows", path, len(full))
	}
	want := make([]string, len(full))
	for i, row := range full {
		want[i] = encoded(a.T, row)
	}
	for _, limit := range []int{1, 3, 20, 100} {
		got := a.follow(path, limit, len(want))
		if !slices.Equal(got, want) {
			seen := map[string]int{}
			for _, row := range got {
				seen[row]++
			}
			missing := 0
			for _, row := range want {
				if seen[row] == 0 {
					missing++
				}
			}
			a.Errorf("%s limit %d: %d rows of %d, %d distinct, %d missing", path, limit, len(got), len(want), len(seen), missing)
		}
	}
}

func (a *dataAPI) station(n int, name, city, state string, created time.Time) string {
	a.Helper()
	id := uid("station", n)
	a.exec(`INSERT INTO directory_stations (id, display_name, municipality_code, state, status, created_at) VALUES ($1, $2, $3, $4, 'active', $5)`,
		id, name, city, state, created)
	return id
}

func (a *dataAPI) locate(id string, lat, lon float64, quality string) {
	a.Helper()
	a.exec(`UPDATE directory_stations SET current_point = ST_SetSRID(ST_MakePoint($3, $2), 4326)::geography, current_quality = $4 WHERE id = $1`, id, lat, lon, quality)
}

// week stores one revision of the survey week that starts on start and, when
// current, points the week at it. replaces names the revision it corrects.
func (a *dataAPI) week(n int, start time.Time, status string, current bool, replaces *string) string {
	a.Helper()
	run, id, end := uid("run", n), uid("revision", n), start.AddDate(0, 0, 6)
	a.exec(`INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status) VALUES ($1, $2, $3, 'v1', 'completed')`,
		run, fmt.Sprintf("https://www.gov.br/anp/week-%d.xlsx", n), fmt.Sprintf("sha256:%064d", n))
	a.exec(`INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, status, published_at, supersedes_revision_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, run, start, end, status, end.Add(5*time.Hour+time.Duration(n)*time.Millisecond), replaces)
	if current {
		a.exec(`INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) VALUES ($1, $2, $3)
			ON CONFLICT (survey_start, survey_end) DO UPDATE SET revision_id = EXCLUDED.revision_id, switched_at = clock_timestamp()`, start, end, id)
	}
	return id
}

func (a *dataAPI) price(revision, station, fuel, unit string, milli int64, on time.Time) {
	a.Helper()
	var row int
	if err := a.pool.QueryRow(a.Context(), `SELECT count(*)::int + 1 FROM official_station_prices WHERE revision_id = $1`, revision).Scan(&row); err != nil {
		a.Fatal(err)
	}
	a.exec(`INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, uid("price-"+revision, row), revision, station, fuel, unit, milli, fmt.Sprintf("%d,%03d", milli/1000, milli%1000), on, row)
}

var firstWeek = time.Date(2026, 7, 5, 0, 0, 0, 0, time.UTC)

// The change feed mirrors the catalogue: imports create many stations inside
// one second, some in the same microsecond.
func TestStationChangesFollowsEveryCursorToTheEnd(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	busy := a.now.AddDate(0, 0, -10).Truncate(time.Second)
	for i := range 130 {
		at := busy.Add(time.Duration(i) * 7 * time.Microsecond)
		if i >= 100 {
			at = busy.Add(500 * time.Millisecond)
		}
		a.station(i, fmt.Sprintf("Posto %d", i), "3550308", "SP", at)
	}
	for i := 130; i < 140; i++ {
		a.station(i, fmt.Sprintf("Posto %d", i), "4106902", "PR", busy.Add(time.Duration(i-134)*time.Hour))
	}
	a.station(140, "Posto antigo", "3550308", "SP", a.now.AddDate(0, -3, 0))

	since := a.now.AddDate(0, -4, 0)
	read := func(from time.Time, state string) []adapters.Station {
		full, next, err := a.reader.StationChanges(t.Context(), from, state, everything, false, time.Time{}, "")
		if err != nil || next != "" {
			t.Fatal(err, next)
		}
		return full
	}
	everyPage(a, "/v1/data/stations/changes?since="+since.Format(time.RFC3339), read(since, ""), 141)
	everyPage(a, "/v1/data/stations/changes?state=PR&since="+since.Format(time.RFC3339), read(since, "PR"), 10)
}

// Without since the feed covers the last 30 days. The first page fixes that
// bound: it must not move, or refuse the cursor, while the client pages.
func TestStationChangesKeepsItsDefaultSinceWhilePaging(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	for i := range 25 {
		a.station(i, fmt.Sprintf("Posto %d", i), "3550308", "SP", a.now.AddDate(0, 0, -28).Add(time.Duration(i)*time.Hour))
	}
	a.station(25, "Posto antigo", "3550308", "SP", a.now.AddDate(0, -3, 0))
	// On the edge: inside the 30 days of the first page only.
	a.station(26, "Posto na borda", "3550308", "SP", a.now.AddDate(0, 0, -30).Add(3*time.Second))

	first := a.ok("/v1/data/stations/changes?limit=20")
	items, cursor, since := first["items"].([]any), first["next_cursor"].(string), first["since"].(string)
	if len(items) != 20 || since != "2026-11-22T15:00:01Z" {
		t.Fatal(len(items), since)
	}
	for _, path := range []string{
		"/v1/data/stations/changes?limit=20&cursor=" + cursor,
		// A client may also repeat the since it was told.
		"/v1/data/stations/changes?limit=20&since=" + since + "&cursor=" + cursor,
	} {
		second := a.ok(path)
		if rest := second["items"].([]any); len(rest) != 6 || second["since"] != since || second["next_cursor"] != "" {
			t.Errorf("%s: %d rows, since %v, next %q", path, len(rest), second["since"], second["next_cursor"])
		}
	}
	if code, _ := a.get("/v1/data/stations/changes?limit=20&since=2026-11-01T00:00:00Z&cursor=" + cursor); code != http.StatusBadRequest {
		t.Errorf("a cursor moved to another since gave %d", code)
	}
	full, _, err := a.reader.StationChanges(t.Context(), a.now.AddDate(0, 0, -30), "", everything, false, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	everyPage(a, "/v1/data/stations/changes", full, 25)
}

// Equal distances are common: several registrations share one address point.
func TestNearbyStationsFollowsEveryCursorToTheEnd(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	const lat, lon = -23.55052, -46.633308
	for i := range 130 {
		id := a.station(i, fmt.Sprintf("Posto %d", i), "3550308", "SP", a.now.AddDate(0, -1, 0))
		if i < 60 {
			a.locate(id, lat+0.0071, lon-0.0043, "reviewed")
		} else {
			a.locate(id, lat-0.00073*float64(i-60), lon+0.00061*float64(i%17), "reviewed")
		}
	}
	a.locate(a.station(130, "Posto distante", "3509502", "SP", a.now), -22.9056, -47.0608, "reviewed")

	full, next, err := a.reader.NearbyStations(t.Context(), lat, lon, 15000, everything, false, 0, "")
	if err != nil || next != "" || len(full) != 130 {
		t.Fatal(len(full), next, err)
	}
	everyPage(a, fmt.Sprintf("/v1/data/stations/nearby?lat=%v&lon=%v&radius_m=15000", lat, lon), full, 130)

	// A cursor is a distance from one centre: from another centre it would
	// skip every station nearer than that, with a 200.
	next = a.ok(fmt.Sprintf("/v1/data/stations/nearby?lat=%v&lon=%v&radius_m=15000&limit=100", lat, lon))["next_cursor"].(string)
	for _, centre := range []string{"lat=-23.56&lon=-46.633308", "lat=-23.55052&lon=-46.63"} {
		if code, _ := a.get("/v1/data/stations/nearby?" + centre + "&radius_m=15000&limit=100&cursor=" + next); code != http.StatusBadRequest {
			t.Errorf("a cursor moved to %s gave %d", centre, code)
		}
	}
	if code, _ := a.get("/v1/data/stations/nearby?lat=-23.550520&lon=-46.6333080&radius_m=15000&limit=100&cursor=" + next); code != http.StatusOK {
		t.Errorf("the same centre in other digits gave %d", code)
	}
}

// A delisted station leaves the search, the nearby list, the ranking and the
// benchmarks (B-BR-D13). Its own routes answer, and the change feed, which a
// client uses to mirror the catalogue, still has the row with its status.
func TestDelistedStationsLeaveTheDataLists(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	revision := a.week(1, firstWeek, "published", true, nil)
	const lat, lon = -23.55, -46.63
	want := map[string]bool{}
	for i, status := range []string{"suspended", "active", "revoked", "in review", "active", "active", "active", "suspended"} {
		id := a.station(i, fmt.Sprintf("Posto Lista %d", i), "3550308", "SP", a.now.Add(-time.Hour))
		a.locate(id, lat, lon+0.001*float64(i+1), "reviewed")
		a.exec(`UPDATE directory_stations SET status = $2 WHERE id = $1`, id, status)
		a.price(revision, id, "GASOLINE_REGULAR", "L", 5000+int64(i)*100, firstWeek.AddDate(0, 0, 2))
		if status != "suspended" && status != "revoked" {
			want[id] = true
		}
	}
	for _, path := range []string{
		"/v1/data/stations", "/v1/data/stations?state=SP&municipality_code=3550308", "/v1/data/stations?q=posto%20lista",
		fmt.Sprintf("/v1/data/stations/nearby?lat=%v&lon=%v&radius_m=5000", lat, lon),
		"/v1/data/benchmarks/ranking?fuel_product=GASOLINE_REGULAR", "/v1/data/benchmarks/ranking?fuel_product=GASOLINE_REGULAR&municipality_code=3550308",
	} {
		items := a.ok(path)["items"].([]any)
		if len(items) != len(want) {
			t.Errorf("%s: %d stations, want %d", path, len(items), len(want))
		}
		for _, item := range items {
			row := item.(map[string]any)
			id, found := row["id"].(string)
			if !found {
				id = row["station_id"].(string)
			}
			if !want[id] {
				t.Errorf("%s shows a delisted station: %v", path, row)
			}
		}
	}
	for _, path := range []string{"/v1/data/benchmarks/states/SP", "/v1/data/benchmarks/municipalities/3550308"} {
		item := a.ok(path)["items"].([]any)[0].(map[string]any)
		if item["station_count"] != 5.0 || item["observation_count"] != 5.0 || item["min_milli_brl"] != 5100.0 || item["max_milli_brl"] != 5600.0 || item["mean_milli_brl"] != 5380.0 {
			t.Errorf("%s: %v", path, item)
		}
	}
	delisted := uid("station", 0)
	if station := a.ok("/v1/data/stations/" + delisted)["station"].(map[string]any); station["status"] != "suspended" {
		t.Errorf("the station says %v", station)
	}
	if prices := a.ok("/v1/data/stations/" + delisted + "/prices")["items"].([]any); len(prices) != 1 {
		t.Errorf("%d prices", len(prices))
	}
	if history := a.ok("/v1/data/stations/" + delisted + "/prices/history")["items"].([]any); len(history) != 1 {
		t.Errorf("%d history rows", len(history))
	}
	if changes := a.ok("/v1/data/stations/changes")["items"].([]any); len(changes) != 8 {
		t.Errorf("%d changes, want all 8", len(changes))
	}
}

// A client that mirrors the catalogue has the station as revoked: the feed brings
// it once more when an operator puts it back (B-BR-D14), and the lists show it.
func TestAStationThatWasPutBackComesAgain(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	revision := a.week(1, firstWeek, "published", true, nil)
	const lat, lon = -23.55, -46.63
	ids := make([]string, 8)
	for i := range ids {
		ids[i] = a.station(i, fmt.Sprintf("Posto Volta %d", i), "3550308", "SP", a.now.AddDate(0, 0, i-20))
		a.locate(ids[i], lat, lon+0.001*float64(i+1), "reviewed")
		a.price(revision, ids[i], "GASOLINE_REGULAR", "L", 5000+int64(i)*100, firstWeek.AddDate(0, 0, 2))
	}
	created := a.now.AddDate(0, 0, 2-20).Format(time.RFC3339)
	newest := url.QueryEscape(a.now.AddDate(0, 0, 7-20).Format(time.RFC3339))
	shown := func(path string) []string {
		t.Helper()
		var out []string
		for _, item := range a.ok(path)["items"].([]any) {
			id, found := item.(map[string]any)["id"].(string)
			if !found {
				id = item.(map[string]any)["station_id"].(string)
			}
			out = append(out, id)
		}
		return out
	}
	lists := []string{
		"/v1/data/stations", fmt.Sprintf("/v1/data/stations/nearby?lat=%v&lon=%v&radius_m=5000", lat, lon),
		"/v1/data/benchmarks/ranking?fuel_product=GASOLINE_REGULAR",
	}
	back := ids[2]
	a.exec(`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value) VALUES ($1, $1, 'CNPJ', '55881177000136')`, back)
	for range 2 { // the registry delists it again, and the operator puts it back again
		a.exec(`UPDATE directory_stations SET status = 'revoked' WHERE id = $1`, back)
		a.now = a.now.Add(3 * time.Minute) // longer than an answer is kept
		for _, path := range lists {
			if got := shown(path); len(got) != 7 || slices.Contains(got, back) {
				t.Errorf("%s shows %d stations with one delisted", path, len(got))
			}
		}
		if _, err := directory.NewRepository(a.pool).ReactivateStation(t.Context(), directory.ReactivationRequest{StationID: back, Reason: "operator op-1: synthetic", Apply: true},
			func(ctx context.Context, tx pgx.Tx, record application.AuditRecord) error {
				return adminstore.RecordOperatorAudit(ctx, tx, adminapp.AuditEvent(record))
			}); err != nil {
			t.Fatal(err)
		}
		a.now = a.now.Add(3 * time.Minute)
		for _, path := range lists {
			if got := shown(path); len(got) != 8 {
				t.Errorf("%s shows %d stations after the station was put back", path, len(got))
			}
		}
		for _, path := range []string{"/v1/data/benchmarks/states/SP", "/v1/data/benchmarks/municipalities/3550308"} {
			if item := a.ok(path)["items"].([]any)[0].(map[string]any); item["station_count"] != 8.0 || item["mean_milli_brl"] != 5350.0 {
				t.Errorf("%s: %v", path, item)
			}
		}
		// The client asks from the newest station that it knows.
		if got := shown("/v1/data/stations/changes?since=" + newest); !slices.Equal(got, []string{ids[7], back}) {
			t.Errorf("the feed after the newest station brings %q, want it and %s", got, back)
		}
		if got := shown("/v1/data/stations/changes?state=PR&since=" + newest); len(got) != 0 {
			t.Errorf("the feed of another state brings %q", got)
		}
	}
	since := a.now.AddDate(0, -1, 0)
	full, _, err := a.reader.StationChanges(t.Context(), since, "", everything, false, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if last := full[len(full)-1]; len(full) != 8 || last.ID != back || last.Status != "active" || *last.CreatedAt != created {
		t.Errorf("%d stations, the last one is %+v", len(full), last)
	}
	everyPage(a, "/v1/data/stations/changes?since="+url.QueryEscape(since.Format(time.RFC3339)), full, 8)
}

func TestRevisionsFollowsEveryCursorToTheEnd(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	want := make([]string, 0, 24)
	for i := range 24 {
		id := a.week(i, firstWeek.AddDate(0, 0, 7*i), "published", true, nil)
		if i == 20 {
			id = a.week(100, firstWeek.AddDate(0, 0, 7*i), "published", true, &id)
		}
		want = append(want, id)
	}
	a.week(101, firstWeek.AddDate(0, 0, 7*24), "needs-review", false, nil)
	slices.Reverse(want)

	full, next, err := a.reader.Revisions(t.Context(), everything, "")
	if err != nil || next != "" || len(full) != len(want) {
		t.Fatal(len(full), next, err)
	}
	for i, row := range full {
		if row.ID != want[i] {
			t.Fatalf("row %d is %s, want the newest week first: %s", i, row.ID, want[i])
		}
	}
	everyPage(a, "/v1/data/revisions", full, 24)
}

func TestStationSearchAndHistoryFollowEveryCursorToTheEnd(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	for i := range 110 {
		city, state := "3550308", "SP"
		if i%3 == 0 {
			city, state = "4106902", "PR"
		}
		a.station(i, fmt.Sprintf("Posto Sol %d", i), city, state, a.now)
	}
	for path, minimum := range map[string]int{"/v1/data/stations": 110, "/v1/data/stations?state=PR": 37, "/v1/data/stations?q=sol%201": 12} {
		q, _ := url.Parse(path)
		full, next, err := a.reader.SearchStations(t.Context(), q.Query().Get("state"), "", q.Query().Get("q"), everything, "")
		if err != nil || next != "" {
			t.Fatal(next, err)
		}
		everyPage(a, path, full, minimum)
	}

	station := uid("station", 1)
	for i := range 24 {
		start := firstWeek.AddDate(0, 0, 7*i)
		id := a.week(i, start, "published", true, nil)
		revisions := []string{id}
		if i == 20 {
			revisions = append(revisions, a.week(100, start, "published", true, &id))
		}
		for _, revision := range revisions {
			for j, fuel := range []string{"ETHANOL", "GASOLINE_REGULAR", "DIESEL_S10", "DIESEL_S500", "GASOLINE_ADDITIVED"} {
				a.price(revision, station, fuel, "L", int64(4000+100*j+i), start.AddDate(0, 0, 2))
			}
		}
	}
	full, next, _, err := a.reader.StationHistory(t.Context(), station, "", "", "", "", everything, false, "", "")
	if err != nil || next != "" {
		t.Fatal(next, err)
	}
	everyPage(a, "/v1/data/stations/"+station+"/prices/history", full, 125)
}

// The plan's oldest readable day moves at midnight UTC, when nightly jobs run.
func TestHistoryCursorSurvivesMidnight(t *testing.T) {
	a := newDataAPI(t, domain.PlanStarter)
	a.now = time.Date(2026, 12, 22, 23, 59, 58, 0, time.UTC)
	station := a.station(1, "Posto", "3550308", "SP", a.now)
	for i := range 3 {
		start := firstWeek.AddDate(0, 0, 7*i)
		a.price(a.week(i, start, "published", true, nil), station, "ETHANOL", "L", int64(4000+i), start)
	}
	path := "/v1/data/stations/" + station + "/prices/history?limit=1"
	first := a.ok(path)
	second := a.ok(path + "&cursor=" + first["next_cursor"].(string))
	if first["history_floor_date"] != "2026-06-22" || second["history_floor_date"] != "2026-06-23" {
		t.Fatal(first["history_floor_date"], second["history_floor_date"])
	}
	if item := second["items"].([]any)[0].(map[string]any); item["amount_milli_brl"] != float64(4001) {
		t.Fatal(item)
	}
}

// Cursors sealed before the position carried the whole sort key cannot be
// continued without a repeat or a gap, so they get the documented refusal.
func TestCursorsWithoutTheWholeSortKeyAreRefused(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	id := a.station(1, "Posto", "3550308", "SP", a.now)
	revision := a.week(1, firstWeek, "published", true, nil)
	since := a.now.AddDate(0, -1, 0).Format(time.RFC3339)
	for path, old := range map[string][2]string{
		"/v1/data/stations/changes?limit=3&since=" + since: {"changes:" + since + "::3", since + "|" + id},
		"/v1/data/stations/nearby?limit=3&lat=-23&lon=-46": {"nearby:3000:3", "12.345678:" + id},
		"/v1/data/revisions?limit=3":                       {"revisions:3", revision},
	} {
		sealed := httpapi.Seal([]byte("fedcba9876543210fedcba9876543210"), httpapi.FilterHash(old[0]), old[1], a.now)
		if code, body := a.get(path + "&cursor=" + sealed); code != http.StatusBadRequest || body["error"].(map[string]any)["code"] != "api.invalid_parameter" {
			t.Errorf("%s: %d %v", path, code, body)
		}
	}
}

// BR-API-007: an authenticated revalidation stays free, while both a fresh
// answer and a cached full answer each consume one query.
func TestCachedStationQueriesKeepTheirCallCost(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	a.station(1, "Posto de teste", "3550308", "SP", a.now.Add(-time.Hour))
	get := func(auth bool, condition string, want int) *httptest.ResponseRecorder {
		t.Helper()
		a.now = a.now.Add(time.Second)
		req := httptest.NewRequest(http.MethodGet, "/v1/data/stations", nil)
		if auth {
			req.Header.Set("Authorization", "Bearer "+a.bearer)
		}
		if condition != "" {
			req.Header.Set("If-None-Match", condition)
		}
		rec := httptest.NewRecorder()
		a.router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("status %d, want %d", rec.Code, want)
		}
		return rec
	}
	first := get(true, "", 200)
	tag := first.Header().Get("ETag")
	if tag == "" || !strings.Contains(first.Body.String(), "Posto de teste") {
		t.Fatal("missing station or ETag")
	}
	get(false, tag, 401)
	same := get(true, tag, 304)
	if same.Body.Len() != 0 || same.Header().Get("ETag") != tag {
		t.Fatal("conditional response changed")
	}
	if used := a.ok("/v1/data/usage")["calls_used"]; used != float64(1) {
		t.Fatalf("usage after revalidation: %v", used)
	}
	full := get(true, `"other"`, 200)
	if full.Header().Get("ETag") != tag || full.Body.String() != first.Body.String() {
		t.Fatal("different cached response")
	}
	if used := a.ok("/v1/data/usage")["calls_used"]; used != float64(2) {
		t.Fatalf("usage after full hit: %v", used)
	}
}
