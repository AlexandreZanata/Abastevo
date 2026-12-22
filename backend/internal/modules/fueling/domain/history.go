package domain

import (
	"cmp"
	"slices"
	"strings"
	"time"

	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
)

// Moment is when a company says that something happened: a day of its own
// calendar and, when the sheet has it, the minute.
type Moment struct {
	day, clock string
	minutes    int64
}

// NewMoment reads YYYY-MM-DD and an optional HH:MM.
func NewMoment(day, clock string) (Moment, error) {
	layout, raw := time.DateOnly, day
	if clock != "" {
		layout, raw = time.DateOnly+" 15:04", day+" "+clock
	}
	at, err := time.Parse(layout, raw)
	if err != nil || at.Format(layout) != raw || at.Year() < 1 {
		return Moment{}, ErrInvalid
	}
	return Moment{day: day, clock: clock, minutes: at.Unix() / 60}, nil
}

func (m Moment) Day() string   { return m.day }
func (m Moment) Clock() string { return m.clock }
func (m Moment) Month() string { return m.day[:7] }
func (m Moment) Timed() bool   { return m.clock != "" }

// After says that m certainly did not happen by the other moment.
func (m Moment) After(other Moment) bool {
	if m.Timed() && other.Timed() {
		return m.minutes > other.minutes
	}
	return m.day > other.day
}

// HistoryReading converts what the sheet says in the unit of the vehicle:
// kilometres, or hours as a decimal or as hours and minutes (BR-METER-004).
func HistoryReading(kind meter.Kind, text string) (int64, error) {
	var value meter.Value
	var err error
	hours, minutes, clock := strings.Cut(text, ":")
	switch {
	case kind == meter.Odometer:
		value, err = meter.ParseKilometres(text, nil)
	case kind != meter.HourMeter:
		err = ErrInvalid
	case clock && len(minutes) == 2:
		if minutes[0] == '0' {
			minutes = minutes[1:]
		}
		value, err = meter.ParseHoursMinutes(hours, minutes, nil)
	default:
		value, err = meter.ParseHours(text, nil)
	}
	if err != nil {
		return 0, ErrInvalid
	}
	return value.Count(), nil
}

// Supply is what two records of one fueling have in common.
type Supply struct {
	AssetID        string
	Product        ProductCode
	At             Moment
	Quantity, Paid int64
}

// Similar is the rule of B-BR-EMP-651 for records that may have no time: the
// whole day is then the window (B-BR-EMP-834).
func (s Supply) Similar(other Supply, windowMinutes int64) bool {
	if s.AssetID != other.AssetID || s.Product != other.Product {
		return false
	}
	quantity, paid, day := s.Quantity == other.Quantity, s.Paid == other.Paid, s.At.day == other.At.day
	near := day
	if s.At.Timed() && other.At.Timed() {
		apart := s.At.minutes - other.At.minutes
		near = max(apart, -apart) <= windowMinutes
	}
	return near && (quantity || paid) || day && quantity && paid
}

// ReadingPoint is one declared reading of one meter.
type ReadingPoint struct {
	At    Moment
	Value int64
}

// TrustedReadings answers, in the order received, which readings belong to
// every longest sequence that never goes back. One wrong value is then the only
// one in doubt, and when nothing tells which of them is wrong, all are.
func TrustedReadings(points []ReadingPoint) []bool {
	order := make([]int, len(points))
	untimed := map[string]bool{}
	for i, p := range points {
		order[i] = i
		untimed[p.At.day] = untimed[p.At.day] || !p.At.Timed()
	}
	// Without all the times, the lines of a day follow their readings.
	slices.SortFunc(order, func(a, b int) int {
		x, y := points[a], points[b]
		clock := cmp.Compare(x.At.minutes, y.At.minutes)
		if x.At.day == y.At.day && untimed[x.At.day] {
			clock = 0
		}
		return cmp.Or(cmp.Compare(x.At.day, y.At.day), clock, cmp.Compare(x.Value, y.Value), cmp.Compare(a, b))
	})
	// before[i] and after[i] are the longest sequences that end and start at i.
	before, after, longest := make([]int, len(order)), make([]int, len(order)), 0
	for i := range order {
		before[i] = 1
		for j := range i {
			if points[order[j]].Value <= points[order[i]].Value {
				before[i] = max(before[i], before[j]+1)
			}
		}
		longest = max(longest, before[i])
	}
	for i := len(order) - 1; i >= 0; i-- {
		after[i] = 1
		for j := i + 1; j < len(order); j++ {
			if points[order[i]].Value <= points[order[j]].Value {
				after[i] = max(after[i], after[j]+1)
			}
		}
	}
	places := make([]int, longest+1)
	for i := range order {
		if before[i]+after[i]-1 == longest {
			places[before[i]]++
		}
	}
	trusted := make([]bool, len(points))
	for i, line := range order {
		trusted[line] = before[i]+after[i]-1 == longest && places[before[i]] == 1
	}
	return trusted
}
