// Package application buffers usage counts in memory, writes them to the
// store at least once a minute, and builds the admin report
// (B-BR-USAGE-03, B-BR-USAGE-04).
package application

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
)

// ErrInvalidWindow rejects a report window outside 1…MaxReportDays.
var ErrInvalidWindow = errors.New("usage: invalid report window")

// Key is one daily counter.
type Key struct {
	Day  string
	Step domain.Step
}

// Store persists and reads the daily counters.
type Store interface {
	// Add adds counts to the stored rows in one transaction and, when
	// purgeBefore is set, deletes rows older than that day.
	Add(ctx context.Context, counts map[Key]int64, purgeBefore string) error
	StepCounts(ctx context.Context, from, to string) (map[Key]int64, error)
	// AccountsCreated counts accounts by their Brasília creation day.
	AccountsCreated(ctx context.Context, from, to string) (map[string]int64, error)
	// ActivePaidAccounts counts accounts with a paid production
	// subscription valid at now.
	ActivePaidAccounts(ctx context.Context, now time.Time) (int64, error)
}

// Recorder counts served requests of the fixed table. Only the day and the
// step are kept (B-BR-USAGE-01).
type Recorder struct {
	Store Store
	Now   func() time.Time
	// OnError hears a failed periodic write; the counts stay pending.
	OnError func(error)

	mu        sync.Mutex
	pending   map[Key]int64
	purgedDay string
	flushing  sync.Mutex
}

// Observe counts one served request when it belongs to the table.
func (r *Recorder) Observe(method, route string, status int) {
	step, ok := domain.StepFor(method, route, status)
	if !ok {
		return
	}
	r.Count(step)
}

// Count accepts only the closed, bounded vocabulary of daily counters.
func (r *Recorder) Count(step domain.Step) {
	if !step.Valid() {
		return
	}
	key := Key{Day: domain.Day(r.Now()), Step: step}
	r.mu.Lock()
	if r.pending == nil {
		r.pending = map[Key]int64{}
	}
	r.pending[key]++
	r.mu.Unlock()
}

// Flush writes the pending counts. A failed write puts them back, added to
// whatever arrived meanwhile, except for days that the table would not keep:
// that bounds the memory of an outage that never ends.
func (r *Recorder) Flush(ctx context.Context) error {
	r.flushing.Lock()
	defer r.flushing.Unlock()
	today := domain.Day(r.Now())
	oldest := domain.AddDays(today, -domain.RetentionDays)
	r.mu.Lock()
	counts := r.pending
	r.pending = nil
	purge := ""
	if r.purgedDay != today {
		purge = oldest
	}
	r.mu.Unlock()
	if len(counts) == 0 && purge == "" {
		return nil
	}
	if err := r.Store.Add(ctx, counts, purge); err != nil {
		r.mu.Lock()
		if r.pending == nil {
			r.pending = map[Key]int64{}
		}
		for key, n := range counts {
			if key.Day >= oldest {
				r.pending[key] += n
			}
		}
		r.mu.Unlock()
		return err
	}
	if purge != "" {
		r.mu.Lock()
		r.purgedDay = today
		r.mu.Unlock()
	}
	return nil
}

// Run flushes every interval until ctx ends, then flushes once more with a
// short deadline of its own. A write ends before the next one is due, so a
// server that swallows it cannot stop the ones after it.
func (r *Recorder) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			bounded, cancel := context.WithTimeout(ctx, interval)
			r.flushLogged(bounded)
			cancel()
		case <-ctx.Done():
			final, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			r.flushLogged(final)
			cancel()
			return
		}
	}
}

func (r *Recorder) flushLogged(ctx context.Context) {
	if err := r.Flush(ctx); err != nil && r.OnError != nil {
		r.OnError(err)
	}
}

// DayRow is one day of the report.
type DayRow struct {
	Day             string
	Steps           map[domain.Step]int64
	AccountsCreated int64
}

// Report is the admin usage view.
type Report struct {
	Days               []DayRow
	ActivePaidAccounts int64
}

// Service builds the report.
type Service struct {
	Store Store
	Now   func() time.Time
}

// Report lists the last days, newest first, every day present.
func (s Service) Report(ctx context.Context, days int) (Report, error) {
	if days < 1 || days > domain.MaxReportDays {
		return Report{}, ErrInvalidWindow
	}
	now := s.Now()
	to := domain.Day(now)
	from := domain.AddDays(to, -(days - 1))
	steps, err := s.Store.StepCounts(ctx, from, to)
	if err != nil {
		return Report{}, err
	}
	created, err := s.Store.AccountsCreated(ctx, from, to)
	if err != nil {
		return Report{}, err
	}
	paid, err := s.Store.ActivePaidAccounts(ctx, now)
	if err != nil {
		return Report{}, err
	}
	report := Report{Days: make([]DayRow, 0, days), ActivePaidAccounts: paid}
	for i := 0; i < days; i++ {
		day := domain.AddDays(to, -i)
		row := DayRow{Day: day, Steps: make(map[domain.Step]int64, len(domain.Steps)), AccountsCreated: created[day]}
		for _, step := range domain.Steps {
			row.Steps[step] = steps[Key{Day: day, Step: step}]
		}
		report.Days = append(report.Days, row)
	}
	return report, nil
}
