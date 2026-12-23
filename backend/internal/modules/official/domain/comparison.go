package domain

// Sample rules of the comparison (B-BR-HIST-05 and 06). A week counts for a
// station only when its city had MinCityStations stations with that fuel.
const MinCityStations = 5

// steadyShare is the part of the price, in thousandths, below which a
// difference is not called one.
const steadyShare = 5

// ComparisonWindow is a period of the comparison and the weeks it needs.
type ComparisonWindow struct {
	Weeks    int
	MinWeeks int
}

// ComparisonWindows are the periods served, shortest first. Each needs half of
// its weeks, and the year one quarter: ANP does not visit every station weekly.
var ComparisonWindows = []ComparisonWindow{{4, 2}, {12, 6}, {52, 13}}

// Position says where the price of a station usually stands beside its city.
type Position string

const (
	Below Position = "BELOW"
	Equal Position = "EQUAL"
	Above Position = "ABOVE"
)

// Direction says how the average of a city moved.
type Direction string

const (
	Falling Direction = "FALLING"
	Steady  Direction = "STEADY"
	Rising  Direction = "RISING"
)

// PositionOf reads a mean deviation. base is the price it refers to.
func PositionOf(deviationMilli, baseMilli int64) Position {
	switch {
	case !notable(deviationMilli, baseMilli):
		return Equal
	case deviationMilli < 0:
		return Below
	default:
		return Above
	}
}

// DirectionOf reads the change of a city average from an earlier week.
func DirectionOf(changeMilli, earlierMilli int64) Direction {
	switch {
	case !notable(changeMilli, earlierMilli):
		return Steady
	case changeMilli < 0:
		return Falling
	default:
		return Rising
	}
}

func notable(difference, base int64) bool {
	return max(difference, -difference)*1000 >= base*steadyShare
}
