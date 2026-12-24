package domain

import (
	"testing"
	"time"
)

func TestParseMonth_COIN23(t *testing.T) {
	zone := time.FixedZone("Brasília", -3*60*60)
	edge := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC) // midnight in Brasília
	for name, tc := range map[string]struct {
		value string
		now   time.Time
		want  string
	}{
		"current":                       {"", edge, "2027-01"},
		"last instant of the year":      {"", edge.Add(-1), "2026-12"},
		"a past month":                  {"2026-02", edge, "2026-02"},
		"the oldest":                    {"2026-02", edge.AddDate(0, 0, 30), "2026-02"},
		"too old":                       {"2026-01", edge, ""},
		"next month":                    {"2027-02", edge, ""},
		"tomorrow is next month in UTC": {"2027-01", edge.Add(-1), ""},
		"a day":                         {"2026-12-01", edge, ""},
		"one digit":                     {"2026-1", edge, ""},
		"no month":                      {"2026-13", edge, ""},
	} {
		got, ok := ParseMonth(tc.value, tc.now, zone)
		if ok != (tc.want != "") || got.Label != tc.want {
			t.Errorf("%s: %+v %v, want %q", name, got, ok, tc.want)
		}
	}
	december, _ := ParseMonth("2026-12", edge, zone)
	if !december.End.Equal(edge) || !december.Start.Equal(time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)) {
		t.Errorf("december runs from %s to %s", december.Start, december.End)
	}
}
