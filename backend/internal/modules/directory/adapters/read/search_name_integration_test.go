//go:build integration

package read

import (
	"context"
	"slices"
	"strings"
	"testing"
)

const previousSearchSQL = `SELECT id::text FROM directory_stations
WHERE regexp_replace(display_name, '(^|[^0-9A-Za-z])([0-9]{11}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g') ILIKE '%' || $1 || '%'
   OR regexp_replace(legal_name, '(^|[^0-9A-Za-z])([0-9]{11}|[0-9]{3}[.][0-9]{3}[.][0-9]{3}-[0-9]{2})(?=[^0-9A-Za-z]|$)', '\1', 'g') ILIKE '%' || $1 || '%'
ORDER BY id`

// The indexed column must find exactly what the per-row expression found.
func TestIndexedNameSearchMatchesThePreviousPredicate(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name, legal_name, state, municipality_code)
		SELECT gen_random_uuid(), d, l, 'SP', '3550308' FROM (VALUES
		('Posto São João', 'JOAO DA SILVA 12345678901'), ('Posto 100% Bom', NULL), ('AUTO_POSTO', 'AUTO POSTO LTDA'),
		('Posto 123.456.789-01 Sul', 'x'), ('Ipê', 'IPÊ COMBUSTÍVEIS'), ('C:\Posto', 'barra'), ('Posto Fim', 'Inicio Posto')) v(d, l)`); err != nil {
		t.Fatal(err)
	}
	reader := NewReader(pool)
	for _, q := range []string{"posto", "POSTO", "são", "joão", "JOAO DA", "100%", "%%", "O_P", "ipê", "12345678901", "123.456.789-01", "789-01", `C:\P`, "Fim", "zzz", "to", "Fim Inicio"} {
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
