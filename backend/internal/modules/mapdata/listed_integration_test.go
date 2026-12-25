//go:build integration

package mapdata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// seedListedMap fills the active generation with one assertion for each way in
// which a row names a station, and gives every station a pin of its own.
func seedListedMap(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	const generation = "33333333-3333-4333-8333-333333333333"
	for _, statement := range []string{
		`INSERT INTO directory_stations (id, display_name, state, municipality_code, status, current_quality, current_point)
		SELECT ('00000000-0000-4000-8000-00000000000' || n)::uuid, 'Posto ' || n, 'PR', '4106902', status, 'reviewed',
			ST_SetSRID(ST_MakePoint(-49.2, -25.4), 4326)::geography
		FROM (VALUES (1, 'active'), (2, 'suspended'), (3, 'revoked'), (4, 'in review')) AS s(n, status)`,
		`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value)
		SELECT gen_random_uuid(), id, 'CNPJ', '0112223330000' || right(id::text, 1) FROM directory_stations`,
		// A CNPJ that the suspended station had before does not name it.
		`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value, valid_to)
		VALUES (gen_random_uuid(), '00000000-0000-4000-8000-000000000002', 'CNPJ', '01122233300009', now())`,
		`INSERT INTO map_generations (id, generation_key, format, product_class, visibility, profile_id, profile_sha256,
			rights_sha256, source_revision, assertions_sha256, content_sha256, input_count,
			accepted_count, duplicate_count, quarantined_count, status, activated_at)
		VALUES ('` + generation + `', 'listed', 'abastevo.map-prepared-v1', 'PUBLIC_OVERLAY', 'PUBLIC', 'test', repeat('a', 64), repeat('b', 64),
			'test-source', repeat('c', 64), repeat('d', 64), 1, 1, 0, 0, 'ACTIVE', now())`,
		`INSERT INTO map_assertions (generation_id, assertion_id, source, kind, name, station_id, cnpj, latitude_deg, longitude_deg, point,
			quality, services, clocks, rights, capabilities, assertion_sha256)
		SELECT '` + generation + `', gen_random_uuid(), source, kind, name, ('00000000-0000-4000-8000-00000000000' || station)::uuid, '0112223330000' || cnpj,
			-25.4, -49.2, ST_SetSRID(ST_MakePoint(-49.2, -25.4), 4326)::geography, 'reviewed', ARRAY['FUEL'], '{}', '{}', '{"pin_eligible":true}', repeat('f', 64)
		FROM (VALUES
			('ANP', 'FUEL_STATION', 'active by id', 1, NULL::int), ('ANP', 'FUEL_STATION', 'active by CNPJ', NULL, 1),
			('ANP', 'FUEL_STATION', 'suspended by id', 2, NULL), ('ANP', 'FUEL_STATION', 'suspended by CNPJ', NULL, 2),
			('ANP', 'COMBINED_SITE', 'revoked by id', 3, NULL), ('COMMUNITY', 'FUEL_STATION', 'revoked by CNPJ', NULL, 3),
			('ANP', 'FUEL_STATION', 'unknown status', 4, 4), ('ANP', 'FUEL_STATION', 'no station', NULL, NULL),
			('ANP', 'FUEL_STATION', 'CNPJ out of the directory', NULL, 8), ('ANP', 'FUEL_STATION', 'earlier CNPJ', NULL, 9),
			('OCM', 'CHARGING_SITE', 'charger of a suspended station', 2, 2), ('OSM', 'REFERENCE_POI', 'place of a revoked station', NULL, 3)
		) AS a(source, kind, name, station, cnpj)`,
	} {
		if _, err := pool.Exec(t.Context(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	return generation
}

// kept are the assertions that name no delisted station, and those that show
// something else than a station.
var kept = []string{
	"CNPJ out of the directory", "active by CNPJ", "active by id", "charger of a suspended station",
	"earlier CNPJ", "no station", "place of a revoked station", "unknown status",
}

// A delisted station leaves the map (B-BR-D13), named by its id or by its CNPJ.
// A charger or another place beside it stays.
func TestDelistedStationsLeaveTheMapAssertions(t *testing.T) {
	pool := freshDB(t)
	generation := seedListedMap(t, pool)
	read := func(source string) []string {
		t.Helper()
		var names []string
		for after := ""; ; {
			items, next, err := NewStore(pool).Query(t.Context(), generation, Query{
				MinLat: -26, MaxLat: -25, MinLon: -50, MaxLon: -49, Source: source, Limit: 3, AfterID: after,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range items {
				names = append(names, item.Name)
			}
			if next == "" {
				slices.Sort(names)
				return names
			}
			after = next
		}
	}
	if got := read("ANP"); !slices.Equal(got, kept) {
		t.Errorf("ANP map %q, want %q", got, kept)
	}
	if got, want := read("COMMUNITY"), []string{"charger of a suspended station", "place of a revoked station"}; !slices.Equal(got, want) {
		t.Errorf("community map %q, want %q", got, want)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE directory_stations SET status = 'active'`); err != nil {
		t.Fatal(err)
	}
	if got := read("ANP"); len(got) != 11 {
		t.Errorf("ANP map with every station active: %q", got)
	}
}

// The static overlay shows the same stations: neither a pin of the directory nor
// a row of another source brings a delisted one back.
func TestDelistedStationsLeaveTheStaticOverlay(t *testing.T) {
	pool := freshDB(t)
	seedListedMap(t, pool)
	read := func() (int, []string) {
		t.Helper()
		root := t.TempDir()
		result, err := BuildStaticOverlay(t.Context(), pool, StaticOverlayOptions{OutputRoot: root})
		if err != nil {
			t.Fatal(err)
		}
		files, err := filepath.Glob(filepath.Join(root, "current", "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, file := range files {
			if strings.HasSuffix(file, "manifest.json") {
				continue
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var overlay staticOverlayUF
			if err := json.Unmarshal(raw, &overlay); err != nil {
				t.Fatal(err)
			}
			for _, assertion := range overlay.Assertions {
				names = append(names, assertion.Name)
			}
		}
		slices.Sort(names)
		return result.Counts.Assertions, names
	}
	// The pin of a listed station replaces the rows with its CNPJ.
	want := []string{
		"CNPJ out of the directory", "Posto 1", "Posto 4", "active by id", "charger of a suspended station",
		"earlier CNPJ", "no station", "place of a revoked station",
	}
	if count, names := read(); count != len(want) || !slices.Equal(names, want) {
		t.Errorf("%d assertions %q, want %q", count, names, want)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE directory_stations SET status = 'active'`); err != nil {
		t.Fatal(err)
	}
	if _, names := read(); !slices.Contains(names, "Posto 2") || !slices.Contains(names, "Posto 3") {
		t.Errorf("overlay with every station active: %q", names)
	}
}
