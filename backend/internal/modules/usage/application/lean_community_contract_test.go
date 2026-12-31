package application

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// ledger is a table with the two effects that Store.Add promises.
type ledger struct {
	Store
	rows map[Key]int64
	away bool
	// during is a request that arrives while the write runs.
	during func()
}

func (l *ledger) Add(_ context.Context, counts map[Key]int64, purgeBefore string) error {
	if arrive := l.during; arrive != nil {
		l.during = nil
		arrive()
	}
	if l.away {
		return errors.New("away")
	}
	for key, n := range counts {
		l.rows[key] += n
	}
	for key := range l.rows {
		if purgeBefore != "" && key.Day < purgeBefore {
			delete(l.rows, key)
		}
	}
	return nil
}

func (l *ledger) StepCounts(context.Context, string, string) (map[Key]int64, error) {
	return l.rows, nil
}
func (l *ledger) AccountsCreated(context.Context, string, string) (map[string]int64, error) {
	return map[string]int64{}, nil
}
func (l *ledger) ActivePaidAccounts(context.Context, time.Time) (int64, error) { return 0, nil }
func (l *ledger) Summary(context.Context, string, string) (Overview, map[string]int64, error) {
	return Overview{}, nil, nil
}

func TestLeanCommunityUsageRecorder(t *testing.T) {
	type in struct{ Events []int }
	type out struct{ Pending, Stored [][]int64 }
	const write, outage, tomorrow = 10, 11, 12
	// The last minute of a day in Brasília, which is already the next one in UTC.
	first := time.Date(2025, 3, 1, 23, 59, 0, 0, domain.Brasilia)
	left := func(counts map[Key]int64) [][]int64 {
		rows := [][]int64{}
		for key, n := range counts {
			day, err := time.ParseInLocation(time.DateOnly, key.Day, domain.Brasilia)
			if err != nil {
				t.Fatal(err)
			}
			rows = append(rows, []int64{int64(day.Sub(first.Add(-24*time.Hour)) / (24 * time.Hour)),
				int64(slices.Index(domain.Steps, key.Step)), n})
		}
		slices.SortFunc(rows, slices.Compare)
		return rows
	}
	leancontract.Replay(t, "community/usage-recorder", func(c in) out {
		now, table := first, &ledger{rows: map[Key]int64{}}
		r := &Recorder{Store: table, Now: func() time.Time { return now }}
		for i, event := range c.Events {
			switch event {
			case write, outage:
				table.away = event == outage
				// The next request comes during the write: it must count as if it came after it.
				if i+1 < len(c.Events) && c.Events[i+1] < write {
					table.during = func() { r.Count(domain.Steps[c.Events[i+1]]) }
				}
				_ = r.Flush(t.Context())
			case tomorrow:
				now = now.AddDate(0, 0, 1)
			default:
				if i > 0 && (c.Events[i-1] == write || c.Events[i-1] == outage) && table.during == nil {
					continue // It was counted during the write.
				}
				table.during = nil
				r.Count(domain.Steps[event])
			}
		}
		return out{Pending: left(r.pending), Stored: left(table.rows)}
	})
}

func TestLeanCommunityUsageWindow(t *testing.T) {
	type in struct{ Days int }
	today := time.Date(2026, 3, 2, 2, 59, 0, 0, time.UTC)
	ages := func(days []string) []int {
		answer := []int{}
		for _, day := range days {
			at, err := time.Parse(time.DateOnly, day)
			if err != nil {
				t.Fatal(err)
			}
			answer = append(answer, int(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Sub(at)/(24*time.Hour)))
		}
		return answer
	}
	leancontract.Replay(t, "community/usage-window", func(c in) []int {
		now := func() time.Time { return today }
		report, err := Service{Store: &ledger{}, Now: now}.Report(t.Context(), c.Days)
		overview, overviewErr := Dashboard{Store: &ledger{}, Now: now}.Report(t.Context(), c.Days)
		var days, other []string
		for i := range report.Days {
			days, other = append(days, report.Days[i].Day), append(other, overview.Days[i].Day)
		}
		if !slices.Equal(days, other) || (err == nil) != (overviewErr == nil) || (err == nil) != (len(days) > 0) {
			t.Errorf("%d days: the two reports differ", c.Days)
		}
		return ages(days)
	})
}

func TestLeanCommunityUsagePool(t *testing.T) {
	type in struct{ Totals []int64 }
	type out struct {
		Shown  []int64
		Pooled int64
	}
	states := []string{"AC", "BA", "CE", "DF", "ES", "GO", "MA", "MG", "MS"}
	now := time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "community/usage-pool", func(c in) out {
		var answers []out
		for _, kind := range []string{"visits", "accounts", "requests"} {
			read := func(r Region) int64 {
				return map[string]int64{"visits": r.Visits, "accounts": r.Accounts, "requests": r.Requests}[kind]
			}
			rows := map[Key]int64{{"2026-03-02", domain.Step(kind + ":unknown")}: 1}
			for i, n := range c.Totals {
				// Two days of one state are one total.
				rows[Key{"2026-03-02", domain.Step(kind + ":" + states[i])}] = n / 2
				rows[Key{"2026-03-01", domain.Step(kind + ":" + states[i])}] = n - n/2
			}
			report, err := Dashboard{Store: &ledger{rows: rows}, Now: func() time.Time { return now }}.Report(t.Context(), 2)
			if err != nil {
				t.Fatal(err)
			}
			answer := out{Shown: make([]int64, len(c.Totals))}
			for _, region := range report.Regions {
				if region.Region == "other" {
					answer.Pooled = read(region)
				} else if i := slices.Index(states, region.Region); i >= 0 {
					answer.Shown[i] = read(region)
				}
			}
			answers = append(answers, answer)
		}
		for _, other := range answers[1:] {
			if other.Pooled != answers[0].Pooled || !slices.Equal(other.Shown, answers[0].Shown) {
				t.Errorf("%v: the indicators are pooled differently", c.Totals)
			}
		}
		return answers[0]
	})
}
