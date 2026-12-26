package application

import "time"

// PhotoRegistryMonths is how long the record of a photo refuses its bytes to
// another submission (B-BR-C03), in calendar months of UTC.
const PhotoRegistryMonths = 12

// PhotoRegistryCutoff is the instant before which the record of a photo has
// served its whole period.
func PhotoRegistryCutoff(now time.Time) time.Time {
	now = now.UTC()
	cutoff := now.AddDate(0, -PhotoRegistryMonths, 0)
	if cutoff.Day() != now.Day() {
		// 29 February has no equal a year before: the last day of that month,
		// not 1 March, or a record of that day would leave too early.
		cutoff = cutoff.AddDate(0, 0, -cutoff.Day())
	}
	return cutoff
}
