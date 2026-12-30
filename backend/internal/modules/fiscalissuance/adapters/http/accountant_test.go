package http

import (
	"testing"
)

// The bodies are closed: no company, no cursor and no other spelling.
func TestAccountantBodiesAreClosed(t *testing.T) {
	var income incomeQuery
	if err := income.UnmarshalJSON([]byte(`{"from":"2026-01","to":"2026-12"}`)); err != nil || income.From != "2026-01" || income.To != "2026-12" {
		t.Fatal(income, err)
	}
	for _, raw := range []string{`null`, `[]`, `{}`, `{"from":"2026-01"}`, `{"from":"2026-01","to":""}`, `{"from":"2026-01","to":null}`, `{"from":"2026-01","to":"2026-12","org_id":"x"}`, `{"From":"2026-01","to":"2026-12"}`} {
		if new(incomeQuery).UnmarshalJSON([]byte(raw)) == nil {
			t.Error("accepted", raw)
		}
	}
	if err := new(ageingQuery).UnmarshalJSON([]byte(` {} `)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`null`, `[]`, `""`, `{"month":"2026-01"}`, `{"today":null}`} {
		if new(ageingQuery).UnmarshalJSON([]byte(raw)) == nil {
			t.Error("accepted", raw)
		}
	}
}
