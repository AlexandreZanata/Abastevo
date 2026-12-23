package domain

import (
	"cmp"
	"slices"
)

// Area is Brazil when empty, a state, or a city of a state.
type Area struct{ State, City string }

// AreaVisits is how many visits one driver made in one city in a month. State
// and City are empty for a station whose place is unknown.
type AreaVisits struct {
	Account, Alias, State, City string
	Visits                      int64
}

// Driver is an account of the ranking and its public alias.
type Driver struct{ Account, Alias string }

// DriverVisits is one line of a board. Every area shares the driver, because a
// board stays in memory.
type DriverVisits struct {
	*Driver
	Visits int64
}

// MonthBoard orders the drivers of a month by visits, and by alias on a tie, in
// Brazil and in every state and city (B-BR-COIN-23, -25).
type MonthBoard struct{ areas map[Area][]DriverVisits }

// NewMonthBoard adds up the cities. A visit belongs to one station, so to one
// city, and is never counted twice.
func NewMonthBoard(rows []AreaVisits) *MonthBoard {
	type key struct {
		area    Area
		account string
	}
	lines, at, drivers := map[Area][]DriverVisits{}, map[key]int{}, map[string]*Driver{}
	add := func(area Area, row AreaVisits) {
		k := key{area, row.Account}
		i, ok := at[k]
		if !ok {
			i = len(lines[area])
			at[k] = i
			lines[area] = append(lines[area], DriverVisits{Driver: drivers[row.Account]})
		}
		lines[area][i].Visits += row.Visits
	}
	for _, row := range rows {
		if drivers[row.Account] == nil {
			drivers[row.Account] = &Driver{row.Account, row.Alias}
		}
		add(Area{}, row)
		if row.State == "" {
			continue
		}
		add(Area{State: row.State}, row)
		if row.City != "" {
			add(Area{row.State, row.City}, row)
		}
	}
	for _, line := range lines {
		slices.SortFunc(line, func(a, b DriverVisits) int {
			return cmp.Or(cmp.Compare(b.Visits, a.Visits), cmp.Compare(a.Alias, b.Alias))
		})
	}
	return &MonthBoard{areas: lines}
}

// Top is the first lines of an area.
func (b *MonthBoard) Top(area Area, limit int) []DriverVisits {
	return b.areas[area][:min(limit, len(b.areas[area]))]
}

// Place ranks a driver that has these visits now among the others of the
// board, and says how many visits the place above has; zero for the first.
func (b *MonthBoard) Place(area Area, alias string, visits int64) (place, above int64) {
	place = 1
	for _, other := range b.areas[area] {
		if other.Alias == alias {
			continue // the own line may be older than the own count
		}
		if other.Visits < visits || other.Visits == visits && other.Alias > alias {
			break
		}
		place, above = place+1, other.Visits
	}
	return place, above
}
