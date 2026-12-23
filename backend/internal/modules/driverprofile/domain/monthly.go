package domain

import "time"

// MonthlyHistory is how many calendar months the monthly ranking answers,
// with the current one (B-BR-COIN-23).
const MonthlyHistory = 12

// A guardian has at least GuardianDays days with a visit in GuardianWindow
// (B-BR-COIN-24).
const (
	GuardianDays   = 3
	GuardianWindow = 30 * 24 * time.Hour
)

// Month is one calendar month of a time zone; the end is excluded.
type Month struct {
	Label      string // YYYY-MM
	Start, End time.Time
}

// ParseMonth reads YYYY-MM in the zone, or the month of now for an empty
// value. It refuses a future month and one older than MonthlyHistory.
func ParseMonth(value string, now time.Time, zone *time.Location) (Month, bool) {
	now = now.In(zone)
	current := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, zone)
	start := current
	if value != "" {
		var err error
		if start, err = time.ParseInLocation("2006-01", value, zone); err != nil {
			return Month{}, false
		}
	}
	if start.After(current) || start.Before(current.AddDate(0, 1-MonthlyHistory, 0)) {
		return Month{}, false
	}
	return Month{Label: start.Format("2006-01"), Start: start, End: start.AddDate(0, 1, 0)}, true
}
