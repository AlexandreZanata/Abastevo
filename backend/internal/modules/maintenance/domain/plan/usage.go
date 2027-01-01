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

// Carried is a due value of the scale of ServiceDay on the scale that the meter
// has at the last reading: a replaced or reset meter goes on from another value.
// It is unknown after a gap.
func (u ServiceUsage) Carried(due, last int64) (int64, bool) {
	if u.LastDay.IsZero() {
		return due, true
	}
	if u.Moved == nil {
		return 0, false
	}
	return due - (u.From + *u.Moved - last), true
}

// MeterDay is what the meter history knows about the day of a service: the last
// reading before it, or the first one of all when there is none, the last one up
// to its end and the use between them, nil after a gap. A meter that was replaced or reset on that day has two scales.
type MeterDay struct {
	Before, After int64
	Moved         *int64
}

// Scale is what a value of the end of the day needs to be on the scale on which
// the service was read. That is the one of the meter whose values of the day are
// the nearest to the value of the service, and it is unknown when that meter
// left the asset with a value that nobody read.
func (d MeterDay) Scale(service int64) (int64, bool) {
	if d.Moved == nil {
		return 0, apart(service, d.After, d.After) <= apart(service, d.Before, d.Before)
	}
	if apart(service, d.Before, d.Before+*d.Moved) < apart(service, d.After-*d.Moved, d.After) {
		return d.Before + *d.Moved - d.After, true
	}
	return 0, true
}

// apart is how far a value is from a range.
func apart(v, low, high int64) int64 { return max(low-v, v-high, 0) }

// Silent says that the last reading is older than the limit of the company.
func Silent(last, today time.Time, chosen int) bool {
	return !today.Before(last.AddDate(0, 0, SilentLimit(chosen)))
}
