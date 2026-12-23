package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func board() *MonthBoard {
	return NewMonthBoard([]AreaVisits{
		{Account: "b", Alias: "bbbb", State: "MT", City: "5108402", Visits: 3},
		{Account: "a", Alias: "aaaa", State: "SP", City: "3550308", Visits: 1},
		{Account: "f", Alias: "ffff", State: "MT", City: "5103403", Visits: 2},
		{Account: "a", Alias: "aaaa", State: "MT", City: "5103403", Visits: 2},
		{Account: "u", Alias: "uuuu", Visits: 1}, // a station without a place
	})
}

func TestMonthBoardOrdersEachArea_COIN23(t *testing.T) {
	for area, want := range map[Area]string{
		{}:                             "a=3 b=3 f=2 u=1",
		{State: "MT"}:                  "b=3 a=2 f=2",
		{State: "MT", City: "5103403"}: "a=2 f=2",
		{State: "SP"}:                  "a=1",
		{State: "RJ"}:                  "",
		{State: "MT", City: "5100000"}: "",
	} {
		var got []string
		for _, driver := range board().Top(area, 20) {
			got = append(got, fmt.Sprintf("%s=%d", driver.Account, driver.Visits))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%v: %v, want %s", area, got, want)
		}
	}
	if top := board().Top(Area{}, 2); len(top) != 2 || top[1].Account != "b" {
		t.Errorf("limit: %v", top)
	}
}

// The own count is read at once and the others are up to a minute old, so the
// place must follow the own count and never compare a driver with itself.
func TestPlaceFollowsTheOwnCount_COIN25(t *testing.T) {
	brazil := Area{}
	for _, c := range []struct {
		alias                string
		visits, place, above int64
	}{
		{"aaaa", 3, 1, 0},
		{"bbbb", 3, 2, 3}, // a tie goes to the alias
		{"ffff", 2, 3, 3},
		{"ffff", 3, 3, 3}, // one more visit since the count
		{"ffff", 4, 1, 0},
		{"aaaa", 1, 3, 2}, // two prices hidden since the count
		{"cccc", 1, 4, 2}, // the first visit of the month
		{"zzzz", 1, 5, 1},
	} {
		if place, above := board().Place(brazil, c.alias, c.visits); place != c.place || above != c.above {
			t.Errorf("%s with %d: place %d above %d, want %d and %d", c.alias, c.visits, place, above, c.place, c.above)
		}
	}
	if place, above := board().Place(Area{State: "RJ"}, "aaaa", 1); place != 1 || above != 0 {
		t.Errorf("an area without others: %d %d", place, above)
	}
	// Place and Top agree on the same count.
	for i, driver := range board().Top(brazil, 20) {
		alias := strings.Repeat(driver.Account, 4)
		if place, _ := board().Place(brazil, alias, driver.Visits); place != int64(i+1) {
			t.Errorf("%s is %d in the list and %d alone", alias, i+1, place)
		}
	}
	if !slices.Equal(NewMonthBoard(nil).Top(brazil, 5), nil) {
		t.Error("an empty month has drivers")
	}
}
