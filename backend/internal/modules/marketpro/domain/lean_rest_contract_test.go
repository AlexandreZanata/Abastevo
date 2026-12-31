package domain

import (
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-MPRO-02: the usage of one account, in the order of adapters.Service.Analyze. Its lock and its rows are
// tested with a real database.
func TestLeanContractFreeQueries(t *testing.T) {
	type call struct {
		Year, Month                   int
		Paid, Opportunities, Answered bool
		Query                         int
	}
	type in struct{ Calls []call }
	type out struct {
		Runs   bool   `json:"runs"`
		Used   int    `json:"used"`
		Renews [2]int `json:"renews"`
	}
	leancontract.Replay(t, "rest/free-queries", func(c in) []out {
		answers := []out{}
		var history [][]byte
		var renewal time.Time
		for i, one := range c.Calls {
			// The first and the last second of the month in UTC, read on clocks of other places.
			now := time.Date(one.Year, time.Month(one.Month), 1, 0, 0, 0, 0, time.UTC)
			if i%2 == 1 {
				now = now.AddDate(0, 1, 0).Add(-time.Second)
			}
			next := Renews(now.In(time.FixedZone("", (i%25-12)*3600)))
			if !next.Equal(renewal) {
				history, renewal = nil, next
			}
			if next.Location() != time.UTC || !next.After(now) || next.Day() != 1 || next.Hour()+next.Minute()+next.Second() != 0 {
				t.Fatalf("the allowance renews at %s", next)
			}
			path := "/v1/market/pro/compare"
			if one.Opportunities {
				path = "/v1/market/pro/opportunities"
			}
			query := Query(path, []byte(strconv.Itoa(one.Query)))
			err := Admit(one.Paid, history, query)
			if err == nil && one.Answered && !one.Paid && !Repeated(history, query) {
				history = append(history, query)
			}
			answers = append(answers, out{Runs: err == nil, Used: len(history), Renews: [2]int{next.Year(), int(next.Month())}})
		}
		return answers
	})
}

func TestLeanContractPaidCover(t *testing.T) {
	type in struct {
		State    string
		Start    *int64
		End, Now int64
		Reversed bool
	}
	leancontract.Replay(t, "rest/paid-cover", func(c in) bool {
		var start time.Time
		if c.Start != nil {
			start = time.Unix(*c.Start, 0)
		}
		return Covered(c.State, start, time.Unix(c.End, 0), c.Reversed, time.Unix(c.Now, 0))
	})
}
