//go:build integration

package main

import (
	"os"
	"os/exec"
	"strings"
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

// TestMain lets the tests run this program as the refresh does.
func TestMain(m *testing.M) {
	if os.Getenv("STATION_LOAD_TEST_PROGRAM") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// What the supervisor of the refresh reads: counters, and the code of a refusal.
func TestTheProgramAnswersTheSupervisor(t *testing.T) {
	f := orgtest.New(t)
	program := func(args ...string) (string, bool) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
		cmd.Env = append(os.Environ(), "STATION_LOAD_TEST_PROGRAM=1", "ANPFUEL_DATABASE_URL="+f.AdminDSN)
		said, err := cmd.Output()
		return string(said), err == nil
	}
	edition := []string{"--emit-dir", "../../../contracts/testdata/station-prep/datasets/emit-tiny"}
	if said, ok := program(append(edition, "--publish")...); !ok || !strings.Contains(said, " kept_cities=0 ") {
		t.Fatal(said, ok)
	}
	if said, ok := program(append(edition, "--verify")...); !ok || !strings.Contains(said, " kept_cities=0 ") {
		t.Fatal(said, ok)
	}
	// A station that waits for its facts is said, and publishing completes it.
	if _, err := f.Admin.Exec(t.Context(), "UPDATE directory_stations SET facts_source_clock=facts_source_clock - interval '1 day' WHERE id=(SELECT station_id FROM registry_assertions WHERE source='station-prep' AND station_id IS NOT NULL LIMIT 1)"); err != nil {
		t.Fatal(err)
	}
	if said, ok := program(append(edition, "--verify")...); ok || said != "unpublished=1\n" {
		t.Fatal(said, ok)
	}
	if said, ok := program(append(edition, "--publish")...); !ok {
		t.Fatal(said, ok)
	}
	if said, ok := program(append(edition, "--verify")...); !ok {
		t.Fatal(said, ok)
	}
	// One of a few stations is more than 1%.
	if _, err := f.Admin.Exec(t.Context(), "UPDATE directory_stations SET municipality_code='9999999' WHERE id=(SELECT station_id FROM registry_assertions WHERE source='station-prep' AND station_id IS NOT NULL LIMIT 1)"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"--publish", "--verify"} {
		if said, ok := program(append(edition, mode)...); ok || !strings.Contains(said, "refused=city-conflicts\n") {
			t.Errorf("%s: %q, %t", mode, said, ok)
		}
	}
	if _, ok := program("--record-verdict", "anp-registry", "--outcome", "held", "--reason", "city-conflicts", "--edition", "2026-12-26 0123456789ab", "--timeout", "30s"); !ok {
		t.Error("the verdict was not recorded")
	}
	var reason string
	if err := f.Admin.QueryRow(t.Context(), "SELECT reason FROM source_reports WHERE source='anp-registry' AND outcome='held'").Scan(&reason); err != nil || reason != "city-conflicts" {
		t.Error(reason, err)
	}
	for _, wrong := range [][]string{nil, {"--record-verdict", "anp-registry", "--publish"}, append(edition, "--record-verdict", "anp-registry")} {
		if _, ok := program(wrong...); ok {
			t.Errorf("%q was accepted", wrong)
		}
	}
}
