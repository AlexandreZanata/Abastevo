package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

func TestOpsSourcesSaysHowEachSourceIs(t *testing.T) {
	day := func(text string) time.Time {
		at, err := time.Parse(time.DateOnly, text)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	checks := map[string]sourcehealth.Check{
		sourcehealth.Survey: {
			State: sourcehealth.Held, Reason: "price-jump", Since: day("2026-12-19"), EditionOn: day("2026-12-12"),
			Detail: "2026-12-13 price-jump", CheckedAt: day("2026-12-25").Add(11 * time.Hour),
		},
		sourcehealth.Tolls:    {State: sourcehealth.Late, Reason: sourcehealth.ReasonOld, Since: day("2026-12-20"), EditionOn: day("2026-06-22"), CheckedAt: day("2026-12-25").Add(11 * time.Hour)},
		sourcehealth.Fines:    {State: sourcehealth.Off, Reason: sourcehealth.ReasonOff, Since: day("2026-12-01"), CheckedAt: day("2026-12-25").Add(11 * time.Hour)},
		sourcehealth.Cities:   {State: sourcehealth.Healthy, Since: day("2026-12-01"), FailedDays: 2, CheckedAt: day("2026-12-25").Add(11 * time.Hour)},
		sourcehealth.Registry: {State: sourcehealth.Healthy, Since: day("2026-12-01"), EditionOn: day("2026-12-24"), CheckedAt: day("2026-12-23").Add(11 * time.Hour)},
	}
	var listed []sourcehealth.Listed
	for _, source := range sourcehealth.Sources() {
		check, checked := checks[source.ID]
		listed = append(listed, sourcehealth.Listed{Source: source, Check: check, Checked: checked})
	}
	var out bytes.Buffer
	if err := writeHealth(listed, &out); err != nil {
		t.Fatal(err)
	}
	lines := map[string]string{}
	for line := range strings.Lines(out.String()) {
		if fields := strings.Fields(line); len(fields) > 0 {
			lines[fields[0]] = strings.Join(fields, " ")
		}
	}
	for source, want := range map[string]string{
		sourcehealth.Survey:   "anp-survey HELD 2026-12-19 2026-12-12 price-jump: the price of a fuel moved more than 25% in the same stations (2026-12-13 price-jump)",
		sourcehealth.Tolls:    "road-tolls LATE 2026-12-20 2026-06-22 older-than-limit: the newest data is older than the limit of this source; it is renewed by hand",
		sourcehealth.Fines:    "anp-fines OFF 2026-12-01 - switched-off: it is switched off, and people see nothing of it",
		sourcehealth.Cities:   "ibge-cities HEALTHY 2026-12-01 - no answer for 2 days",
		sourcehealth.Registry: "anp-registry HEALTHY 2026-12-01 2026-12-24 checked on 2026-12-23",
		sourcehealth.Vehicles: "vehicle-economy - - - not checked yet",
		"checked":             "checked 2026-12-25 11:00 UTC",
	} {
		if lines[source] != want {
			t.Errorf("%s:\n got %q\nwant %q", source, lines[source], want)
		}
	}
	if len(lines) != len(sourcehealth.Sources())+2 { // the title and the hour
		t.Errorf("%d lines:\n%s", len(lines), out.String())
	}

	out.Reset()
	for i := range listed {
		listed[i] = sourcehealth.Listed{Source: listed[i].Source}
	}
	if err := writeHealth(listed, &out); err != nil || out.String() != "sources: no check yet, see docs/operations/source-health.md\n" {
		t.Errorf("before the first check: %q, %v", out.String(), err)
	}
}
