package sourcehealth

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The proof counts days from 2026-12-01, so its pause is the one of that year end.
func leanPricesDay(day int) time.Time { return time.Date(2026, 12, 1+day, 0, 0, 0, 0, time.UTC) }

func leanPricesDate(day *int) time.Time {
	if day == nil {
		return time.Time{}
	}
	return leanPricesDay(*day)
}

func TestLeanPricesSourceAge(t *testing.T) {
	type in struct {
		From  int  `json:"from"`
		Limit int  `json:"limit"`
		Pause bool `json:"pause"`
		Day   int  `json:"day"`
	}
	leancontract.Replay(t, "prices/source-age", func(c in) bool {
		return Limit{Days: c.Limit, YearEndPause: c.Pause}.passed(leanPricesDay(c.From), leanPricesDay(c.Day))
	})
}

func TestLeanPricesSourceState(t *testing.T) {
	type in struct {
		Limit     *int     `json:"limit"`
		SecondDay bool     `json:"second_day"`
		Day       int      `json:"day"`
		Off       bool     `json:"off"`
		Served    bool     `json:"served"`
		Held      []string `json:"held"`
		Loaded    *int     `json:"loaded"`
		Moved     bool     `json:"moved"`
		Second    bool     `json:"second"`
		Answer    string   `json:"answer"`
		Before    struct {
			State  string `json:"state"`
			Reason string `json:"reason"`
			Since  int    `json:"since"`
			Answer string `json:"answer"`
			Failed int    `json:"failed"`
			Loaded *int   `json:"loaded"`
		} `json:"before"`
	}
	type out struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
		Since  int    `json:"since"`
		Answer string `json:"answer"`
		Failed int    `json:"failed"`
	}
	leancontract.Replay(t, "prices/source-state", func(c in) out {
		source := Source{ID: "synthetic", NewerOnSecondDay: c.SecondDay}
		if c.Limit != nil {
			source.Limit = &Limit{Days: *c.Limit}
		}
		signal := Signal{Off: c.Off, Served: c.Served, Held: c.Held, EditionOn: leanPricesDate(c.Loaded)}
		if c.Moved {
			signal.Old = ReasonDiesel
		}
		if c.Second {
			signal.Note = ReasonSecond
		}
		got := Decide(source, leanPricesDay(c.Day), signal, c.Answer, Check{
			State: State(c.Before.State), Reason: c.Before.Reason, Since: leanPricesDay(c.Before.Since), Answer: c.Before.Answer,
			FailedDays: c.Before.Failed, EditionOn: leanPricesDate(c.Before.Loaded),
		})
		return out{
			State: string(got.State), Reason: got.Reason, Since: int(got.Since.Sub(leanPricesDay(0)).Hours() / 24), Answer: got.Answer, Failed: got.FailedDays,
		}
	})
}
