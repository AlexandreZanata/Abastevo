package codes

import (
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

func find(t *testing.T, table, query string) app.CodeCandidates {
	t.Helper()
	q := app.CodeQuery{Table: table, Query: query}
	if !q.Valid() {
		t.Fatal("invalid query", query)
	}
	out, ok := Search(q)
	if !ok || out.Table != table || out.Currency != "UNCONFIRMED" || len(out.SourceHash) != 64 || len(out.Edition) != 10 || out.Candidates == nil {
		t.Fatal("incomplete provenance", table, out.Edition)
	}
	return out
}

// B-BR-FIS-269. One match is still a list, and no field marks a choice.
func TestSearchShowsCandidates(t *testing.T) {
	for _, c := range []struct {
		table, query, code, label string
	}{
		{app.CodeService, "1401", "140101", "Lubrificação"},
		{app.CodeService, "14.01.01", "140101", "Lubrificação"},
		{app.CodeService, "RESTAURACAO conserto", "140101", "Lubrificação"},
		{app.CodeNBS, "1.2001.20.00", "120012000", "computadores"},
		{app.CodeNBS, "reparação de computadores", "120012000", "computadores"},
		{app.CodeCity, "sorriso mt", "5107925", "SORRISO (MT)"},
		{app.CodeCity, "5107925", "5107925", "SORRISO (MT)"},
	} {
		found := false
		out := find(t, c.table, c.query)
		for _, v := range out.Candidates {
			found = found || v.Code == c.code && strings.Contains(v.Label, c.label)
		}
		if !found || out.More {
			t.Fatal("missing candidate", c.query, len(out.Candidates))
		}
	}
	for _, query := range []string{"99999", "zzzz", "''", "--"} {
		if out := find(t, app.CodeService, query); len(out.Candidates) != 0 || out.More {
			t.Fatal("invented a candidate", query)
		}
	}
	// A broad search is cut, says so and stays in the order of the codes.
	out := find(t, app.CodeCity, "sa")
	if len(out.Candidates) != app.MaxCandidates || !out.More {
		t.Fatal("unbounded search", len(out.Candidates))
	}
	for i := 1; i < len(out.Candidates); i++ {
		if out.Candidates[i-1].Code >= out.Candidates[i].Code {
			t.Fatal("candidates are ranked")
		}
	}
	if _, ok := Search(app.CodeQuery{Table: "NCM", Query: "filtro"}); ok {
		t.Fatal("unknown table answered")
	}
}

func TestTablesAreWhole(t *testing.T) {
	for name, want := range map[string]int{app.CodeService: 335, app.CodeNBS: 917, app.CodeCity: 5571} {
		if got := len(tables()[name].entries); got != want {
			t.Fatal(name, got)
		}
	}
	if list(strings.Replace(service, "010101", "010102", 1), digest(service), 335, 6) != nil ||
		list("010101 without tab\n", digest("010101 without tab\n"), 1, 6) != nil || list("010101\tx\n", digest("010101\tx\n"), 2, 6) != nil {
		t.Fatal("accepted a changed table")
	}
}
