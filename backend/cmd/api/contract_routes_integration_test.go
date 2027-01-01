//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

// migratedDatabase creates a disposable database at the current schema.
func migratedDatabase(t *testing.T, prefix string) (string, *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("ANPFUEL_TEST_DATABASE_URL must name disposable test infrastructure")
	}
	control, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close(context.Background()) })
	name := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	if _, err := control.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := control.Exec(context.Background(), "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	if _, err := migratetest.Apply(ctx, parsed.String(), dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	owner, err := pgx.Connect(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(context.Background()) })
	return parsed.String(), owner
}

func contractDocument(t *testing.T) *openapi3.T {
	t.Helper()
	document, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "..", "contracts", "openapi", "v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return document
}

// Operations that this composition leaves out, with the switch that adds them.
// An entry that starts to answer fails the test, so the list cannot go stale.
var notComposed = map[string]string{
	"GET /v1/map/packages/{package_id}":                                                     "no offline map package is published",
	"GET /v1/map/regions/{region}/manifest":                                                 "no offline map package is published",
	"GET /v1/integrations/orgs/{org_id}/connections/{connection_id}/accounting/{export_id}": "no partner integration is approved",
	"POST /v1/data/orgs/{org_id}/datasets/{dataset_key}/regional-series":                    "no company data product is on sale",
	"POST /v1/pauta/referral":                                                               "ANPFUEL_PAUTA_AFFILIATES",
}

var pathParameter = regexp.MustCompile(`\{([a-z_]+)\}`)

// samplePath fills path and required query parameters with well-formed values
// that name nothing.
func samplePath(t *testing.T, path string, item *openapi3.PathItem, operation *openapi3.Operation) string {
	t.Helper()
	query := url.Values{}
	values := map[string]string{}
	for _, parameters := range []openapi3.Parameters{item.Parameters, operation.Parameters} {
		for _, reference := range parameters {
			p := reference.Value
			value := sampleValue(p.Name, p.Schema)
			if p.In == "path" {
				values[p.Name] = value
			} else if p.In == "query" && p.Required {
				query.Set(p.Name, value)
			}
		}
	}
	filled := pathParameter.ReplaceAllStringFunc(path, func(token string) string {
		value := values[strings.Trim(token, "{}")]
		if value == "" {
			t.Fatalf("%s: parameter %s has no sample", path, token)
		}
		return url.PathEscape(value)
	})
	if len(query) > 0 {
		filled += "?" + query.Encode()
	}
	return filled
}

func sampleValue(name string, reference *openapi3.SchemaRef) string {
	fixed := map[string]string{
		"region": "br", "package_id": "none", "cnpj": "11222333000181", "public_alias": "abcd-efgh-jkmn", "municipality_code": "3550308", "state": "SP",
		"fuel_product": "GASOLINE_REGULAR", "product": "GASOLINE_REGULAR", "fuel": "GASOLINE_REGULAR", "unit": "L",
		"lat": "-23.55", "lon": "-46.63", "min_lat": "-23.6", "min_lon": "-46.7", "max_lat": "-23.5", "max_lon": "-46.6",
		"revision": strings.Repeat("0", 64), "sample_ref": "sample:none", "decision_sequence": "1", "metric": "OBSERVATION_PRICE", "group_by": "STATION",
	}
	if value, ok := fixed[name]; ok {
		return value
	}
	if reference != nil && reference.Value != nil && len(reference.Value.Enum) > 0 {
		return fmt.Sprint(reference.Value.Enum[0])
	}
	return "00000000-0000-4000-8000-000000000000"
}

// documentedAnswer reports how an answer departs from the operation: an
// undocumented status, an undocumented media type or a body that its schema
// refuses.
func documentedAnswer(operation *openapi3.Operation, response *http.Response, body []byte) error {
	reference := operation.Responses.Status(response.StatusCode)
	if reference == nil {
		reference = operation.Responses.Default()
	}
	if reference == nil {
		return fmt.Errorf("status %d is not documented", response.StatusCode)
	}
	media, _, _ := strings.Cut(response.Header.Get("Content-Type"), ";")
	if len(body) == 0 {
		return nil
	}
	content := reference.Value.Content.Get(media)
	if content == nil {
		return fmt.Errorf("status %d with undocumented media type %q", response.StatusCode, media)
	}
	if media != "application/json" || content.Schema == nil {
		return nil
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return fmt.Errorf("status %d is not JSON: %w", response.StatusCode, err)
	}
	if err := content.Schema.Value.VisitJSON(value); err != nil {
		return fmt.Errorf("status %d departs from its schema: %w", response.StatusCode, err)
	}
	return nil
}

func probe(t *testing.T, h apiHarness, method, path string, body []byte) (*http.Response, []byte) {
	t.Helper()
	response, err := h.client.Do(h.req(method, path, body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, raw
}

// Every operation of the contract is mounted in the real process and answers a
// caller without credentials with a documented status and body. A removed
// route, a renamed route, a crash and an undocumented refusal all fail here.
func TestEveryContractOperationAnswersAsDocumented(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_contract")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	settings := []string{"ANPFUEL_ENTERPRISE_ENABLED=true", "ANPFUEL_FORUM_ENABLED=true", "ANPFUEL_ACCOUNT_EXPORT_ENABLED=true",
		"ANPFUEL_ADMIN_KEY_SHA256=" + strings.Repeat("ab", 32), "ANPFUEL_ADMIN_ALLOWED_CIDRS=127.0.0.1/32", "ANPFUEL_ADMIN_ORIGIN=https://admin.test.invalid",
		"ANPFUEL_ADMIN_TOTP_KEY=" + base64.StdEncoding.EncodeToString(make([]byte, 32))}
	for key, value := range fiscalTestBilling() {
		settings = append(settings, key+"="+value)
	}
	h, _ := startAPIProcess(t, login.dsn(t, ownerDSN), settings...)
	document := contractDocument(t)

	checked, absent := 0, []string{}
	for _, path := range document.Paths.InMatchingOrder() {
		item := document.Paths.Value(path)
		for method, operation := range item.Operations() {
			name := method + " " + path
			var body []byte
			if operation.RequestBody != nil {
				body = []byte("{}")
			}
			response, raw := probe(t, h, method, samplePath(t, path, item, operation), body)
			for attempt := 0; response.StatusCode == http.StatusTooManyRequests && attempt < 20; attempt++ {
				time.Sleep(time.Second)
				response, raw = probe(t, h, method, samplePath(t, path, item, operation), body)
			}
			unmounted := bytes.Equal(bytes.TrimSpace(raw), []byte("Not Found")) || response.StatusCode == http.StatusMethodNotAllowed
			if unmounted {
				absent = append(absent, name)
				continue
			}
			checked++
			if response.StatusCode == http.StatusInternalServerError {
				t.Errorf("%s: internal error %s", name, raw)
			} else if err := documentedAnswer(operation, response, raw); err != nil {
				t.Errorf("%s: %v: %.200s", name, err, raw)
			}
			if operation.Security != nil && len(*operation.Security) > 0 && response.StatusCode < 400 {
				t.Errorf("%s: a protected operation answered %d without credentials", name, response.StatusCode)
			}
		}
	}
	slices.Sort(absent)
	for _, name := range absent {
		if notComposed[name] == "" {
			t.Errorf("%s: in the contract but not mounted", name)
		}
	}
	for name := range notComposed {
		if !slices.Contains(absent, name) {
			t.Errorf("%s: listed as not composed but it answers", name)
		}
	}
	t.Logf("%d operations answered, %d not composed", checked, len(absent))
}

// expectedReadsSeed is a small directory with two survey weeks, so every
// expected value below can be worked out by hand.
const expectedReadsSeed = `
INSERT INTO directory_stations (id, display_name, legal_name, address, municipality_code, state, current_point, current_quality) VALUES
 ('a0000000-0000-4000-8000-000000000001', 'Posto Alfa', 'Alfa Combustiveis Ltda', '{"street":"Avenida Central","number":"100","municipio":"Cidade Modelo","uf":"MT"}', '5107925', 'MT', ST_SetSRID(ST_MakePoint(-55.7100, -12.5400), 4326)::geography, 'reviewed'),
 ('a0000000-0000-4000-8000-000000000002', 'Posto Beta', NULL, '{}', '5107925', 'MT', ST_SetSRID(ST_MakePoint(-55.7200, -12.5400), 4326)::geography, 'reviewed'),
 ('a0000000-0000-4000-8000-000000000003', 'Auto Posto Gama', NULL, '{}', '3550308', 'SP', NULL, NULL);
INSERT INTO directory_identifiers (id, station_id, kind, normalized_value) VALUES
 ('a1000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000001', 'CNPJ', '11222333000181');
INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status) VALUES
 ('b0000000-0000-4000-8000-000000000001', 'https://source.test.invalid/week-1.xlsx', repeat('1', 64), 'test', 'completed'),
 ('b0000000-0000-4000-8000-000000000002', 'https://source.test.invalid/week-2.xlsx', repeat('2', 64), 'test', 'completed');
INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, published_at, status) VALUES
 ('c0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000001', '2026-01-04', '2026-01-10', '2026-01-12T12:00:00Z', 'published'),
 ('c0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000002', '2026-01-11', '2026-01-17', '2026-01-19T12:00:00Z', 'published');
INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) VALUES
 ('2026-01-04', '2026-01-10', 'c0000000-0000-4000-8000-000000000001'), ('2026-01-11', '2026-01-17', 'c0000000-0000-4000-8000-000000000002');
INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row) VALUES
 ('d0000000-0000-4000-8000-000000000001', 'c0000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000001', 'GASOLINE_REGULAR', 'L', 6190, '6,19', '2026-01-06', 1),
 ('d0000000-0000-4000-8000-000000000002', 'c0000000-0000-4000-8000-000000000002', 'a0000000-0000-4000-8000-000000000001', 'GASOLINE_REGULAR', 'L', 6290, '6,29', '2026-01-13', 1),
 ('d0000000-0000-4000-8000-000000000003', 'c0000000-0000-4000-8000-000000000002', 'a0000000-0000-4000-8000-000000000002', 'GASOLINE_REGULAR', 'L', 6090, '6,09', '2026-01-13', 2),
 ('d0000000-0000-4000-8000-000000000004', 'c0000000-0000-4000-8000-000000000002', 'a0000000-0000-4000-8000-000000000003', 'GASOLINE_REGULAR', 'L', 5890, '5,89', '2026-01-14', 3),
 ('d0000000-0000-4000-8000-000000000005', 'c0000000-0000-4000-8000-000000000002', 'a0000000-0000-4000-8000-000000000001', 'ETHANOL', 'L', 4190, '4,19', '2026-01-13', 4);
`

var expectedReads = []string{
	"/v1/stations?state=MT&municipality_code=5107925",
	"/v1/stations?state=MT&municipality_code=5107925&limit=1",
	"/v1/stations?q=gama",
	"/v1/stations?state=SP&q=alfa",
	"/v1/stations/nearby?lat=-12.54&lon=-55.71&radius_m=2000",
	"/v1/stations/nearby?lat=-12.54&lon=-55.71&radius_m=500",
	"/v1/stations/a0000000-0000-4000-8000-000000000001",
	"/v1/stations/by-cnpj/11222333000181",
	"/v1/stations/a0000000-0000-4000-8000-000000000001/prices",
	"/v1/stations/a0000000-0000-4000-8000-000000000001/official-prices?fuel_product=GASOLINE_REGULAR",
	"/v1/stations/a0000000-0000-4000-8000-000000000001/official-prices?limit=1",
	"/v1/stations/a0000000-0000-4000-8000-000000000003/profile",
	"/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY&metric=OBSERVATION_PRICE&group_by=STATION&sort=ASC",
	"/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=COUNTRY&metric=AREA_MEAN&group_by=STATE&sort=DESC",
	"/v1/prices/ranking?source=ANP_WEEKLY&survey_week_start=2026-01-11&fuel=GASOLINE_REGULAR&unit=L&geography=MUNICIPALITY&uf=MT&ibge_code=5107925&metric=OBSERVATION_PRICE&group_by=STATION&sort=DESC",
	"/v1/prices/ranking?source=ANP_WEEKLY&fuel=GASOLINE_REGULAR&unit=L&condition=STANDARD&geography=MUNICIPALITY&uf=MT&ibge_code=5107925&metric=OBSERVATION_PRICE&group_by=STATION&sort=ASC&limit=20",
	"/v1/public/fuel-prices?fuel=gasolina",
	"/v1/public/fuel-prices?fuel=gasolina-comum&state=MT",
	"/v1/public/fuel-prices?fuel=GASOLINE_REGULAR&city=5107925",
	"/v1/public/fuel-prices?fuel=diesel&city=5107925",
	"/v1/public/fuel-prices?fuel=gasolina&city=Sorriso",
	"/v1/community/summary?state=MT&municipality_code=5107925",
	"/v1/community/feed?state=MT&municipality_code=5107925&fuel_product=GASOLINE_REGULAR",
	"/v1/forum/categories",
	"/v1/forum/posts",
	"/v1/community/drivers/ranking",
	"/v1/community/drivers/monthly",
	"/v1/community/goal?state=MT&municipality_code=5107925",
	"/v1/community/missions?state=MT&municipality_code=5107925",
	"/v1/community/missions?lat=-12.54&lon=-55.71&radius_m=2000&limit=1",
	"/v1/stations/a0000000-0000-4000-8000-000000000001/guardian",
	"/v1/contributors",
	"/v1/stations?limit=0",
	"/v1/stations/a0000000-0000-4000-8000-0000000000ff",
	"/v1/stations/by-cnpj/00000000000000",
}

// ownClock lists values that each answer or each server makes for itself.
var ownClock = map[string]bool{"next_cursor": true, "trace_id": true, "generated_at": true, "evaluated_at": true, "fetched_at": true, "policy_version": true,
	"month": true, "week_starts_at": true, "week_ends_at": true, "citation": true}

func comparableBody(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if text, ok := item.(string); ok && ownClock[key] && text != "" {
				v[key] = "<" + key + ">"
			} else {
				v[key] = comparableBody(item)
			}
		}
	case []any:
		for i := range v {
			v[i] = comparableBody(v[i])
		}
	}
	return value
}

// The public reads return exactly the reviewed answers for a known directory.
// After an intended change, run with ANPFUEL_EXPECTED_READS_WRITE=1 and review
// the difference in testdata.
func TestPublicReadsReturnTheExpectedValues(t *testing.T) {
	ownerDSN, owner := migratedDatabase(t, "api_expected")
	if _, err := owner.Exec(context.Background(), expectedReadsSeed); err != nil {
		t.Fatal(err)
	}
	h, _ := startAPIProcess(t, ownerDSN, "ANPFUEL_FORUM_ENABLED=true")
	document := contractDocument(t)
	type answer struct {
		Request string `json:"request"`
		Status  int    `json:"status"`
		Body    any    `json:"body"`
	}
	var answers []answer
	for _, path := range expectedReads {
		response, raw := probe(t, h, http.MethodGet, path, nil)
		plain, _, _ := strings.Cut(path, "?")
		var operation *openapi3.Operation
		for _, template := range document.Paths.InMatchingOrder() {
			pattern := "^" + pathParameter.ReplaceAllString(template, "[^/]+") + "$"
			if regexp.MustCompile(pattern).MatchString(plain) && document.Paths.Value(template).Get != nil {
				operation = document.Paths.Value(template).Get
				break
			}
		}
		if operation == nil {
			t.Fatalf("%s is not in the contract", path)
		}
		if err := documentedAnswer(operation, response, raw); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		var body, repeated any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		// The same request again gives the same answer, from memory or not.
		// Only the instant the server wrote on it may differ.
		again, raw := probe(t, h, http.MethodGet, path, nil)
		if err := json.Unmarshal(raw, &repeated); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		body = comparableBody(body)
		if again.StatusCode != response.StatusCode || !reflect.DeepEqual(body, comparableBody(repeated)) {
			t.Errorf("%s: a repeated request changed the answer", path)
		}
		answers = append(answers, answer{path, response.StatusCode, body})
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(answers); err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "expected_public_reads.json")
	if os.Getenv("ANPFUEL_EXPECTED_READS_WRITE") == "1" {
		if err := os.WriteFile(golden, buffer.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Skip("wrote the expected answers; review the difference")
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(want, buffer.Bytes()) {
		return
	}
	var expected []struct {
		Request string          `json:"request"`
		Status  int             `json:"status"`
		Body    json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(want, &expected); err != nil {
		t.Fatal(err)
	}
	if len(expected) != len(answers) {
		t.Fatalf("%d expected answers, %d requests", len(expected), len(answers))
	}
	for i, got := range answers {
		var compact bytes.Buffer
		_ = json.Compact(&compact, expected[i].Body)
		body, _ := json.Marshal(got.Body)
		var normalized any
		_ = json.Unmarshal(compact.Bytes(), &normalized)
		wanted, _ := json.Marshal(normalized)
		if expected[i].Request != got.Request || expected[i].Status != got.Status || !bytes.Equal(wanted, body) {
			t.Errorf("%s\n want %d %s\n  got %d %s", got.Request, expected[i].Status, wanted, got.Status, body)
		}
	}
}
