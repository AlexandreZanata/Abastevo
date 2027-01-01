package plan

import "time"

// SilentDays is the default of BR-MAINT-009: how long an asset with a usage
// trigger may go without a reading before its managers are told. The company
// may choose from MinSilentDays to MaxSilentDays.
const SilentDays, MinSilentDays, MaxSilentDays = 30, 7, 90

// SilentLimit is the choice of the company, zero while it made none.
func SilentLimit(chosen int) int {
	if chosen == 0 {
		return SilentDays
	}
	return chosen
}

// ServiceUsage is what the meter history knows about the use of an asset since
// a service (BR-MAINT-003). Every reading in it is valid now.
type ServiceUsage struct {
	// ServiceDay is the local day of the service and Baseline the value of the
	// meter at it, on the scale that the meter had that day.
	ServiceDay time.Time
	Baseline   int64
	// From is the reading at which the history starts to count: the last one up
	// to the end of ServiceDay, or the first one after it.
	From int64
	// Moved is the cumulative use from that reading to the last one, across
	// replaced and reset meters; nil when the history has a gap.
	Moved *int64
	// LastDay is the local day of the last reading, zero without one.
	LastDay time.Time
}

// Used is the use since the service. It is unknown, never zero, while no
// reading came after the service (BR-MAINT-009).
func (u ServiceUsage) Used() (int64, bool) {
	if u.Moved == nil || u.LastDay.IsZero() || u.LastDay.Before(u.ServiceDay) {
		return 0, false
	}
	used := *u.Moved + u.From - u.Baseline
	if u.LastDay.Equal(u.ServiceDay) && used <= 0 {
		return 0, false
	}
	return used, true
}

// Silent says that the last reading is older than the limit of the company.
func Silent(last, today time.Time, chosen int) bool {
	return !today.Before(last.AddDate(0, 0, SilentLimit(chosen)))
}
