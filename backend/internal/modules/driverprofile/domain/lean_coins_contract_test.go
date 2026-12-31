package domain

import (
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanMonth [2]int

func TestLeanContractRankingMonth(t *testing.T) {
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	type in struct {
		Now   [6]int // the clock of Brasília
		Month *leanMonth
	}
	month := func(at time.Time) leanMonth { return leanMonth{at.Year(), int(at.Month())} }
	leancontract.Replay(t, "coins/ranking-month", func(c in) *[2]leanMonth {
		value := ""
		if c.Month != nil {
			value = fmt.Sprintf("%04d-%02d", c.Month[0], c.Month[1])
		}
		now := time.Date(c.Now[0], time.Month(c.Now[1]), c.Now[2], c.Now[3], c.Now[4], c.Now[5], 0, zone).UTC()
		got, ok := ParseMonth(value, now, zone)
		if !ok {
			return nil
		}
		if got.Label != got.Start.Format("2006-01") || got.Start.Day() != 1 || got.Start.Hour() != 0 ||
			got.End.Day() != 1 || got.End.Hour() != 0 {
			t.Errorf("%v: %+v does not go from one midnight to another", c, got)
		}
		return &[2]leanMonth{month(got.Start), month(got.End)}
	})
}

func TestLeanContractRankingPlace(t *testing.T) {
	type in struct {
		Rows   [][4]int64 // driver, state, city, visits; zero is an unknown place
		Area   [2]int64
		Driver int64
		Visits int64
	}
	type out struct {
		Top          [][2]int64
		Place, Above int64
	}
	name := func(prefix string, number int64) string {
		if number == 0 {
			return ""
		}
		return fmt.Sprintf("%s%02d", prefix, number)
	}
	alias := func(driver int64) string { return fmt.Sprintf("driver-%02d", driver) }
	leancontract.Replay(t, "coins/ranking-place", func(c in) out {
		var rows []AreaVisits
		number := map[string]int64{}
		for _, r := range c.Rows {
			number[alias(r[0])] = r[0]
			rows = append(rows, AreaVisits{
				Account: fmt.Sprintf("account-%d", 9-r[0]), Alias: alias(r[0]),
				State: name("S", r[1]), City: name("C", r[2]), Visits: r[3],
			})
		}
		board, area := NewMonthBoard(rows), Area{State: name("S", c.Area[0]), City: name("C", c.Area[1])}
		got := out{Top: [][2]int64{}}
		for _, line := range board.Top(area, 100) {
			got.Top = append(got.Top, [2]int64{number[line.Alias], line.Visits})
		}
		got.Place, got.Above = board.Place(area, alias(c.Driver), c.Visits)
		return got
	})
}
