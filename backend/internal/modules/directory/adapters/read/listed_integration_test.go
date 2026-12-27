//go:build integration

package read

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

// statusCNPJs are the CNPJs of the stations of seedStatuses, in order.
var statusCNPJs = []string{
	"11222333000181", "11222333000262", "11222333000343", "11222333000424",
	"11222333000505", "11222333000696", "11222333000777", "11222333000858",
}

// seedStatuses puts one station of each status in one city, on one line that
// goes away from the centre: the stations out of the lists are the closest.
func seedStatuses(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `
		WITH seed (n, status) AS (VALUES (1, 'suspended'), (2, 'revoked'), (3, 'suspended'), (4, 'active'),
			(5, 'revoked'), (6, 'inactive'), (7, 'active'), (8, 'suspended')),
		station AS (
			INSERT INTO directory_stations (id, display_name, municipality_code, state, status, current_quality, current_point)
			SELECT ('00000000-0000-4000-8000-00000000000' || n)::uuid, 'Posto Lista ' || n, '3550308', 'SP', status, 'reviewed',
				ST_SetSRID(ST_MakePoint(-46.63 + n * 0.001, -23.55), 4326)::geography
			FROM seed RETURNING id
		)
		INSERT INTO directory_identifiers (id, station_id, kind, normalized_value)
		SELECT gen_random_uuid(), id, 'CNPJ', ($1::text[])[right(id::text, 1)::int] FROM station`, statusCNPJs); err != nil {
		t.Fatal(err)
	}
}

// walkLists reads every public list to its end, two stations at a time, and
// returns the last digit of the stations each one shows.
func walkLists(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	reader, index := NewReader(pool), readyIndex(t, pool)
	out := map[string]string{}
	search := func(name, state, city, q string) {
		for after := ""; ; {
			page, next, err := reader.Search(t.Context(), mustSearch(t, state, city, q, 2, after))
			if err != nil {
				t.Fatal(err)
			}
			for _, station := range page {
				out[name] += station.ID[len(station.ID)-1:]
			}
			if next == "" {
				return
			}
			if len(page) != 2 {
				t.Fatalf("%s: a page of %d stations says that another one follows", name, len(page))
			}
			after = next
		}
	}
	search("country", "", "", "")
	search("state", "SP", "", "")
	search("city", "SP", "3550308", "")
	search("name", "SP", "", "Posto Lista")
	search("name in the city", "", "3550308", "Lista")
	nearby := func(name string, page func(application.NearbyFilter) ([]application.NearbyStation, string)) {
		for key := ""; ; {
			filter, err := application.ValidateNearby(-23.55, -46.63, 15000, 2, key)
			if err != nil {
				t.Fatal(err)
			}
			stations, next := page(filter)
			for _, station := range stations {
				out[name] += station.ID[len(station.ID)-1:]
			}
			if next == "" {
				return
			}
			if len(stations) != 2 {
				t.Fatalf("%s: a page of %d stations says that another one follows", name, len(stations))
			}
			key = next
		}
	}
	nearby("nearby in the database", func(filter application.NearbyFilter) ([]application.NearbyStation, string) {
		stations, next, err := reader.Nearby(t.Context(), filter)
		if err != nil {
			t.Fatal(err)
		}
		return stations, next
	})
	nearby("nearby in memory", func(filter application.NearbyFilter) ([]application.NearbyStation, string) {
		raw, next, ok := index.NearbyPage(filter)
		if !ok {
			t.Fatal("a fresh index did not answer")
		}
		var stations []application.NearbyStation
		if err := json.Unmarshal(raw, &stations); err != nil {
			t.Fatal(err)
		}
		return stations, next
	})
	return out
}

// A suspended or revoked station leaves every list (B-BR-D13), and the pages of
// the others stay full. A status that no rule describes stays in the lists.
func TestDelistedStationsLeaveTheLists(t *testing.T) {
	pool := freshPool(t)
	seedStatuses(t, pool)
	lists := walkLists(t, pool)
	if len(lists) != 7 {
		t.Fatalf("%d lists were read", len(lists))
	}
	for name, got := range lists {
		if got != "467" {
			t.Errorf("%s shows the stations %q, want 467", name, got)
		}
	}
}

// Its own page and the lookup by CNPJ keep answering: favourites, history and
// shared links open the station by one of the two.
func TestDelistedStationsKeepTheirPage(t *testing.T) {
	pool := freshPool(t)
	seedStatuses(t, pool)
	reader := NewReader(pool)
	for n, cnpj := range statusCNPJs {
		digit := string(rune('1' + n))
		id := "00000000-0000-4000-8000-00000000000" + digit
		detail, err := reader.Detail(t.Context(), id)
		if err != nil || detail.ID != id || detail.DisplayName != "Posto Lista "+digit || detail.Coordinates == nil {
			t.Errorf("page of the station %s: %+v, %v", digit, detail, err)
		}
		found, err := reader.ByCNPJ(t.Context(), cnpj)
		if err != nil || found.ID != id {
			t.Errorf("CNPJ of the station %s: %+v, %v", digit, found, err)
		}
	}
}

// The lists follow the status alone: nothing else has to happen for a station to
// leave them or to come back.
func TestStationReturnsToTheListsWithItsStatus(t *testing.T) {
	pool := freshPool(t)
	seedStatuses(t, pool)
	for _, step := range []struct{ status, want string }{{"active", "4567"}, {"suspended", "467"}, {"revoked", "467"}, {"active", "4567"}} {
		if _, err := pool.Exec(t.Context(), `UPDATE directory_stations SET status = $1 WHERE id = '00000000-0000-4000-8000-000000000005'`, step.status); err != nil {
			t.Fatal(err)
		}
		for name, got := range walkLists(t, pool) {
			if got != step.want {
				t.Errorf("%s with the status %s shows %q, want %q", name, step.status, got, step.want)
			}
		}
	}
}

// The copy in memory notices a new status at its next check.
func TestNearbyIndexFollowsTheStatus(t *testing.T) {
	pool := freshPool(t)
	seedStatuses(t, pool)
	index := readyIndex(t, pool)
	filter, err := application.ValidateNearby(-23.55, -46.63, 15000, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ status, closest string }{{"active", "1"}, {"revoked", "4"}, {"active", "1"}, {"suspended", "4"}, {"in review", "1"}} {
		if _, err := pool.Exec(t.Context(), `UPDATE directory_stations SET status = $1 WHERE id = '00000000-0000-4000-8000-000000000001'`, step.status); err != nil {
			t.Fatal(err)
		}
		if err := index.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if items, _, ok := index.NearbyPage(filter); !ok || !strings.Contains(string(items), `"display_name":"Posto Lista `+step.closest+`"`) {
			t.Errorf("with the status %s the closest station is %s, want %s", step.status, items, step.closest)
		}
	}
}

// A page is found by the same index as before when many stations are out of the
// lists, and it reads little more than the stations it returns.
func TestListsKeepTheirIndexes(t *testing.T) {
	pool := freshPool(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO directory_stations (id, display_name, state, municipality_code, status, current_quality, current_point)
		SELECT gen_random_uuid(), 'Posto ' || n || CASE WHEN n % 901 = 0 THEN ' Raridade' ELSE '' END, 'SP',
			CASE WHEN n <= 1500 THEN '3550308' ELSE (3500000 + n % 200)::text END,
			CASE n % 10 WHEN 0 THEN 'suspended' WHEN 1 THEN 'revoked' ELSE 'active' END, 'reviewed',
			ST_SetSRID(ST_MakePoint(-46.63 + ((n * 7919) % 401 - 200) / 100.0, -23.55 + ((n * 104729) % 397 - 198) / 100.0), 4326)::geography
		FROM generate_series(1::bigint, 40000) AS n`); err != nil {
		t.Fatal(err)
	}
	// With the default target the planner sees a random part of the rows, and one
	// sample in about 25 makes the rare name look common.
	if _, err := pool.Exec(t.Context(), `ALTER TABLE directory_stations ALTER COLUMN public_search_name SET STATISTICS 1000`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `ANALYZE directory_stations`); err != nil {
		t.Fatal(err)
	}
	near, err := application.ValidateNearby(-23.55, -46.63, 15000, 20, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range []struct {
		query, index string
		most         float64 // rows any scan may read
		read         func(*Reader) (int, error)
	}{
		{"ListStations", "directory_stations_pkey", 60, func(r *Reader) (int, error) {
			page, _, err := r.Search(t.Context(), mustSearch(t, "", "", "", 20, ""))
			return len(page), err
		}},
		{"ListCityStations", "directory_stations_city_page_idx", 60, func(r *Reader) (int, error) {
			page, _, err := r.Search(t.Context(), mustSearch(t, "SP", "3550308", "", 20, ""))
			return len(page), err
		}},
		{"SearchStations", "directory_stations_public_search_idx", 60, func(r *Reader) (int, error) {
			page, _, err := r.Search(t.Context(), mustSearch(t, "", "", "Raridade", 20, ""))
			return len(page), err
		}},
		{"NearbyStations", "directory_stations_current_point_idx", 200, func(r *Reader) (int, error) {
			page, _, err := r.Nearby(t.Context(), near)
			return len(page), err
		}},
	} {
		t.Run(list.query, func(t *testing.T) {
			tracer := &searchTracer{name: list.query}
			config := pool.Config()
			config.ConnConfig.Tracer = tracer
			traced, err := pgxpool.NewWithConfig(t.Context(), config)
			if err != nil {
				t.Fatal(err)
			}
			defer traced.Close()
			found, err := list.read(NewReader(traced))
			if err != nil || found != 20 {
				t.Fatalf("%d stations, %v", found, err)
			}
			if !strings.Contains(tracer.sql, "'suspended', 'revoked'") {
				t.Fatalf("the statement does not leave stations out:\n%s", tracer.sql)
			}
			tx, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			if _, err := tx.Exec(t.Context(), `SET LOCAL plan_cache_mode = force_custom_plan`); err != nil {
				t.Fatal(err)
			}
			var raw []byte
			if err := tx.QueryRow(t.Context(), "EXPLAIN (ANALYZE, FORMAT JSON) "+tracer.sql, tracer.args...).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var plan []struct{ Plan scanNode }
			if err := json.Unmarshal(raw, &plan); err != nil {
				t.Fatal(err)
			}
			scans := plan[0].Plan.scans()
			used := false
			for _, scan := range scans {
				used = used || scan.Index == list.index
				if scan.Type == "Seq Scan" || scan.Rows+scan.Removed > list.most {
					t.Errorf("%s reads %.0f rows of %s through %q", scan.Type, scan.Rows+scan.Removed, list.query, scan.Index)
				}
			}
			if !used {
				t.Errorf("%s does not use %s: %+v", list.query, list.index, scans)
			}
			t.Logf("%+v", scans)
		})
	}
}

type scanNode struct {
	Type    string     `json:"Node Type"`
	Index   string     `json:"Index Name"`
	Rows    float64    `json:"Actual Rows"`
	Removed float64    `json:"Rows Removed by Filter"`
	Plans   []scanNode `json:"Plans"`
}

// scans returns the nodes of the plan that read a table or an index.
func (n scanNode) scans() []scanNode {
	var out []scanNode
	if strings.HasSuffix(n.Type, "Scan") && !slices.Contains([]string{"CTE Scan", "Subquery Scan"}, n.Type) {
		out = append(out, scanNode{Type: n.Type, Index: n.Index, Rows: n.Rows, Removed: n.Removed})
	}
	for _, child := range n.Plans {
		out = append(out, child.scans()...)
	}
	return out
}
