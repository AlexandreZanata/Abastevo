//go:build integration

package read

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const previousSearchSQL = `SELECT id::text FROM directory_stations
WHERE regexp_replace(display_name, '(^|[^0-9A-Za-z])([0-9]{9}-?[0-9]{2}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g') ILIKE '%' || $1 || '%'
   OR regexp_replace(legal_name, '(^|[^0-9A-Za-z])([0-9]{9}-?[0-9]{2}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g') ILIKE '%' || $1 || '%'
ORDER BY id`

// The indexed column must find exactly what the per-row expression found.
func TestIndexedNameSearchMatchesThePreviousPredicate(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name, legal_name, state, municipality_code)
		SELECT gen_random_uuid(), d, l, 'SP', '3550308' FROM (VALUES
		('Posto São João', 'JOAO DA SILVA 12345678901'), ('Posto 100% Bom', NULL), ('AUTO_POSTO', 'AUTO POSTO LTDA'),
		('Posto 123.456.789-01 Sul', 'x'), ('Posto Norte', 'MARIA SOUZA 123456789-01'), ('Ipê', 'IPÊ COMBUSTÍVEIS'), ('C:\Posto', 'barra'), ('Posto Fim', 'Inicio Posto')) v(d, l)`); err != nil {
		t.Fatal(err)
	}
	reader := NewReader(pool)
	for _, q := range []string{"posto", "POSTO", "são", "joão", "JOAO DA", "100%", "%%", "O_P", "ipê", "12345678901", "123.456.789-01", "123456789-01", "maria souza", "789-01", `C:\P`, "Fim", "zzz", "to", "Fim Inicio"} {
		rows, err := pool.Query(ctx, previousSearchSQL, escapeLike(q))
		if err != nil {
			t.Fatal(err)
		}
		want := []string{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			want = append(want, id)
		}
		found, _, err := reader.Search(ctx, mustSearch(t, "", "", q, 50, ""))
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, s := range found {
			got = append(got, s.ID)
		}
		if !slices.Equal(want, got) {
			t.Errorf("%q: previous %v, indexed %v", q, want, got)
		}
	}
}

func TestRareNameSearchUsesTheTrigramIndex(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name) SELECT gen_random_uuid(), 'Posto Comum ' || n FROM generate_series(1, 20000) n; ANALYZE directory_stations`); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `EXPLAIN SELECT id FROM directory_stations WHERE public_search_name ILIKE '%' || $1 || '%' ORDER BY id LIMIT 21`, "zanzibar")
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if !strings.Contains(plan.String(), "directory_stations_public_search_idx") {
		t.Fatalf("rare name scans the table:\n%s", plan.String())
	}
}

// Every page of a city must come from the index in id order, whatever the size
// of the city, and match the general list.
func TestCityPagesReadOnlyTheirRows(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name, state, municipality_code)
		SELECT gen_random_uuid(), 'Posto ' || n, CASE WHEN n % 50 = 0 THEN NULL ELSE 'SP' END, CASE WHEN n <= 1500 THEN '3550308' ELSE (3500000 + n % 200)::text END
		FROM generate_series(1, 6000) n; ANALYZE directory_stations`, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	queries := directory.New(pool)
	for _, state := range []string{"", "SP", "RJ"} {
		after := ""
		for page := range 4 {
			want, err := queries.ListStations(ctx, directory.ListStationsParams{State: state, Municipality: "3550308", AfterID: after, LimitPlusOne: 21})
			if err != nil {
				t.Fatal(err)
			}
			got, err := queries.ListCityStations(ctx, directory.ListCityStationsParams{State: state, Municipality: "3550308", AfterID: after, LimitPlusOne: 21})
			if err != nil || len(got) != len(want) {
				t.Fatalf("state %q page %d: %d rows, want %d, err=%v", state, page, len(got), len(want), err)
			}
			for i := range got {
				if !reflect.DeepEqual(directory.ListStationsRow(got[i]), want[i]) {
					t.Fatalf("state %q page %d row %d differs", state, page, i)
				}
			}
			if len(got) == 0 {
				break
			}
			after = got[len(got)-1].ID.String()
		}
	}
	tracer := &searchTracer{name: "ListCityStations"}
	config := pool.Config().Copy()
	config.ConnConfig.Tracer = tracer
	traced, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	if page, _, err := NewReader(traced).Search(ctx, mustSearch(t, "SP", "3550308", "", 20, "")); err != nil || len(page) != 20 {
		t.Fatalf("reader page: %d rows, err=%v", len(page), err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL plan_cache_mode = force_custom_plan`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, "EXPLAIN "+tracer.sql, tracer.args...)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(plan, "\n"); !strings.Contains(text, "directory_stations_city_page_idx") || strings.Contains(text, "Sort") {
		t.Fatalf("a city page sorts its stations:\n%s", text)
	}
}
