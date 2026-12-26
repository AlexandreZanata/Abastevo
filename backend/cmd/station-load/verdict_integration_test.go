//go:build integration

package main

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func TestTheVerdictOfASourceStaysInTheDatabase(t *testing.T) {
	f := orgtest.New(t)
	read := func() (outcome, reason, edition string, age time.Duration) {
		t.Helper()
		var at time.Time
		if err := f.Admin.QueryRow(t.Context(), "SELECT outcome, reason, edition, checked_at FROM source_reports WHERE source = 'anp-registry'").Scan(&outcome, &reason, &edition, &at); err != nil {
			t.Fatal(err)
		}
		return outcome, reason, edition, time.Since(at)
	}
	for _, v := range []verdict{
		{source: "anp-registry", outcome: "held", reason: "row-drop", edition: "2026-12-26 0123456789ab"},
		{source: "anp-registry", outcome: "ok", reason: "kept-cities", edition: "2026-12-27 ba9876543210"},
		{source: "anp-registry", outcome: "ok"},
	} {
		if err := recordVerdict(t.Context(), f.Admin, v); err != nil {
			t.Fatal(err)
		}
		if outcome, reason, edition, age := read(); outcome != v.outcome || reason != v.reason || edition != v.edition || age > time.Minute {
			t.Errorf("%+v is stored as %s %q %q %s", v, outcome, reason, edition, age)
		}
	}
	// Words of a source never enter, and what is there stays.
	for _, v := range []verdict{
		{source: "anp-registry", outcome: "held", reason: "", edition: ""},
		{source: "anp-registry", outcome: "held", reason: "CNPJ 1", edition: ""},
		{source: "anp-registry", outcome: "perhaps", reason: "row-drop", edition: ""},
		{source: "anp-registry", outcome: "ok", reason: "", edition: "edição"},
	} {
		if recordVerdict(t.Context(), f.Admin, v) == nil {
			t.Errorf("%+v was stored", v)
		}
	}
	if outcome, _, _, _ := read(); outcome != "ok" {
		t.Error("a refused verdict replaced the last one")
	}
	// The older database has no table for it: an error, which the refresh only logs.
	if _, err := f.Admin.Exec(t.Context(), "DROP TABLE source_reports"); err != nil {
		t.Fatal(err)
	}
	if recordVerdict(t.Context(), f.Admin, verdict{source: "anp-registry", outcome: "ok"}) == nil {
		t.Error("stored without a table")
	}
}
