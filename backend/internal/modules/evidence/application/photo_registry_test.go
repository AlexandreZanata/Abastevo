package application

import (
	"testing"
	"time"
)

// B-BR-C03: the record of a photo lasts twelve calendar months of UTC, never
// less, also in a leap year and whatever the zone of the server.
func TestPhotoRegistryLastsTwelveCalendarMonths(t *testing.T) {
	at := func(text string) time.Time {
		t.Helper()
		parsed, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	for name, c := range map[string]struct{ now, cutoff string }{
		"ordinary day":               {"2027-12-26T10:20:30.000005Z", "2026-12-26T10:20:30.000005Z"},
		"across a 29 February":       {"2028-03-01T00:00:00Z", "2027-03-01T00:00:00Z"},
		"on a 29 February":           {"2028-02-29T10:00:00Z", "2027-02-28T10:00:00Z"},
		"year after a 29 February":   {"2029-02-28T10:00:00Z", "2028-02-28T10:00:00Z"},
		"end of a month":             {"2027-08-31T23:59:59Z", "2026-08-31T23:59:59Z"},
		"another day in UTC":         {"2027-12-31T22:30:00-03:00", "2027-01-01T01:30:00Z"},
		"29 February only in Brazil": {"2028-02-29T22:00:00-03:00", "2027-03-01T01:00:00Z"},
	} {
		got := PhotoRegistryCutoff(at(c.now))
		if !got.Equal(at(c.cutoff)) || got.Location() != time.UTC {
			t.Errorf("%s: cutoff %s, want %s", name, got, c.cutoff)
		}
		if !got.AddDate(0, PhotoRegistryMonths, 0).Before(at(c.now).Add(time.Nanosecond)) {
			t.Errorf("%s: a record of %s leaves before its twelve months", name, got)
		}
	}
}
