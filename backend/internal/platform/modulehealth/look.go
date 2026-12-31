package modulehealth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	queries "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/modulehealth"
)

const (
	// Interval is the time between two looks at the answers and the jobs.
	Interval = 5 * time.Minute
	// answersWindow holds the present five minutes and the two before.
	answersWindow = 2 * bucket
	// lateJob is how long due work may wait: longer than a release takes.
	lateJob = 15 * time.Minute
	// questionTimeout bounds each question, so that a check never becomes the
	// load that it looks for (B-BR-MODULE-05).
	questionTimeout = 3 * time.Second
	// eachCompanyBudget bounds one EachCompany check across all batched lookups.
	eachCompanyBudget = 10 * time.Second
	eachCompanyBatch  = 32
	// roundBudget ends a round, so that the next minute never waits for this one.
	roundBudget = 30 * time.Second

	keepSamples   = 8 * 24 * time.Hour
	keepIncidents = 400 * 24 * time.Hour
	keepSignals   = 48 * time.Hour

	signalAnswers = "http"
	signalJobs    = "jobs"
)

// Finding is what one look saw.
type Finding struct {
	Module, Signal string
	Level          Level
	Detail         string
	// Says is the sentence of a check.
	Says string
	Took time.Duration
}

// Looker looks at every module and keeps the incidents.
type Looker struct {
	Pool      *pgxpool.Pool
	Contracts []Contract
	// Revision is the running release.
	Revision string
	Now      func() time.Time
	// DisabledJobs names job kinds intentionally not dispatched in this process.
	// Their queued rows do not raise a late warning, while dead and failing jobs
	// are still reported (B-BR-MODULE-09).
	DisabledJobs []string
	// RoundBudget overrides the default 30-second budget of one Look round.
	RoundBudget time.Duration
	// Changed is told of every incident that opened, got worse or closed.
	Changed func(context.Context, Finding, Event)
}

type signal struct {
	module, name string
	every        time.Duration
	confirm      int32
	see          func(context.Context) Finding
}

// Inspect looks at everything now and writes nothing: the check after a release.
func (l Looker) Inspect(ctx context.Context) ([]Finding, error) {
	signals, err := l.signals(ctx, l.Now())
	if err != nil {
		return nil, err
	}
	found := make([]Finding, 0, len(signals))
	for _, s := range signals {
		start := time.Now()
		one := s.see(ctx)
		one.Took = time.Since(start)
		found = append(found, one)
	}
	return found, nil
}

// Look takes the looks that are due (B-BR-MODULE-04). A fault of one question is
// a look that says nothing; only a fault of the memory itself is an error.
func (l Looker) Look(ctx context.Context) error {
	now := l.Now().UTC()
	return pgx.BeginFunc(ctx, l.Pool, func(tx pgx.Tx) error {
		q := queries.New(tx)
		locked, err := q.LockLooks(ctx)
		if err != nil || !locked {
			return err
		}
		rows, err := q.Signals(ctx)
		if err != nil {
			return err
		}
		before := make(map[string]queries.ModuleSignal, len(rows))
		for _, row := range rows {
			before[row.Module+"/"+row.Signal] = row
		}
		signals, err := l.signals(ctx, now)
		if err != nil {
			return err
		}
		// The oldest look first: when a round has no time for all, the rest
		// comes in the next minute.
		memory := func(s signal) queries.ModuleSignal { return before[s.module+"/"+s.name] }
		slices.SortStableFunc(signals, func(a, b signal) int { return memory(a).LookedAt.Time.Compare(memory(b).LookedAt.Time) })
		budget := l.RoundBudget
		if budget <= 0 {
			budget = roundBudget
		}
		started := time.Now()
		for _, s := range signals {
			row := memory(s)
			if row.LookedAt.Valid && now.Sub(row.LookedAt.Time) < s.wait(row) {
				continue
			}
			if time.Since(started) > budget {
				break
			}
			if err := l.take(ctx, q, s, row, now); err != nil {
				return err
			}
		}
		return tidy(ctx, q, now)
	})
}

// wait is shorter while something is wrong or blind: to confirm it, see it end,
// or retry a failing check promptly (B-BR-MODULE-10). Half a minute is taken off
// so that the tick of the same minute is not lost.
func (s signal) wait(row queries.ModuleSignal) time.Duration {
	every := s.every
	if row.Bad > 0 || row.Open || row.Look == string(Unknown) {
		every = min(every, Interval)
	}
	return every - 30*time.Second
}

func (l Looker) take(ctx context.Context, q *queries.Queries, s signal, row queries.ModuleSignal, now time.Time) error {
	found := s.see(ctx)
	watch := Watch{Level: Healthy}
	if row.Module != "" {
		watch = Watch{Open: row.Open, Level: Level(row.Level), Bad: row.Bad, Clean: row.Clean}
	}
	next, event := watch.Next(found.Level, s.confirm)
	if err := q.SaveSignal(ctx, queries.SaveSignalParams{
		Module: s.module, Signal: s.name, Open: next.Open, Level: string(next.Level), Bad: next.Bad, Clean: next.Clean,
		LookedAt: at(now), Look: string(found.Level), Detail: found.Detail,
	}); err != nil {
		return err
	}
	var err error
	switch event {
	case Opened:
		err = q.OpenIncident(ctx, queries.OpenIncidentParams{
			Module: s.module, Signal: s.name,
			Level: string(next.Level), Detail: found.Detail, Revision: l.Revision, OpenedAt: at(now),
		})
	case Worse:
		_, err = q.WorsenIncident(ctx, queries.WorsenIncidentParams{Module: s.module, Signal: s.name, Level: string(next.Level), Detail: found.Detail})
	case Closed:
		_, err = q.CloseIncident(ctx, queries.CloseIncidentParams{Module: s.module, Signal: s.name, ClosedAt: at(now)})
	}
	if err == nil && event != Nothing && l.Changed != nil {
		l.Changed(ctx, found, event)
	}
	return err
}

func tidy(ctx context.Context, q *queries.Queries, now time.Time) error {
	_, forgot := q.ForgetSignals(ctx, at(now.Add(-keepSignals)))
	_, closed := q.CloseForgotten(ctx, at(now))
	_, samples := q.DeleteOldSamples(ctx, at(now.Add(-keepSamples)))
	_, incidents := q.DeleteOldIncidents(ctx, at(now.Add(-keepIncidents)))
	return errors.Join(forgot, closed, samples, incidents)
}

// signals lists what can be asked now: the answers and the jobs of every module
// that has some, and the checks of the contracts.
func (l Looker) signals(ctx context.Context, now time.Time) ([]signal, error) {
	q := queries.New(l.Pool)
	samples, err := q.SamplesSince(ctx, at(now.Truncate(bucket).Add(-answersWindow)))
	if err != nil {
		return nil, err
	}
	kinds, err := q.JobsByKind(ctx, at(now.Add(-lateJob)))
	if err != nil {
		return nil, err
	}
	answers, work := map[string]queries.SamplesSinceRow{}, map[string][]queries.JobsByKindRow{}
	for _, contract := range l.Contracts {
		answers[contract.Module] = queries.SamplesSinceRow{}
		if len(contract.Jobs) > 0 {
			work[contract.Module] = nil
		}
	}
	for _, row := range samples {
		answers[row.Module] = row
	}
	for _, row := range kinds {
		module := OwnerOfJob(l.Contracts, row.Kind)
		work[module] = append(work[module], row)
	}
	var list []signal
	for module, row := range answers {
		list = append(list, signal{module: module, name: signalAnswers, every: Interval, confirm: 1, see: func(context.Context) Finding {
			return seeAnswers(module, row)
		}})
	}
	disabled := make(map[string]bool, len(l.DisabledJobs))
	for _, kind := range l.DisabledJobs {
		disabled[kind] = true
	}
	for module, rows := range work {
		list = append(list, signal{module: module, name: signalJobs, every: Interval, confirm: 2, see: func(context.Context) Finding {
			return seeJobs(module, rows, disabled)
		}})
	}
	for _, contract := range l.Contracts {
		for _, check := range contract.Checks {
			list = append(list, signal{module: contract.Module, name: check.Name, every: check.Every, confirm: 2, see: func(ctx context.Context) Finding {
				return l.ask(ctx, contract.Module, check, now)
			}})
		}
	}
	slices.SortFunc(list, func(a, b signal) int {
		return strings.Compare(a.module+"/"+a.name, b.module+"/"+b.name)
	})
	return list, nil
}

func seeAnswers(module string, row queries.SamplesSinceRow) Finding {
	return Finding{Module: module, Signal: signalAnswers,
		Level:  JudgeAnswers(Answers{Answered: row.Answered, Failed: row.Failed, Slow: row.Slow}),
		Detail: fmt.Sprintf("answered=%d failed=%d slow=%d refused=%d", row.Answered, row.Failed, row.Slow, row.Refused)}
}

// seeJobs: one job that gave up already needs a person; three say that the kind
// itself does not work. Disabled optional kinds ignore late queued rows only.
func seeJobs(module string, rows []queries.JobsByKindRow, disabled map[string]bool) Finding {
	found := Finding{Module: module, Signal: signalJobs, Level: Healthy}
	var parts []string
	for _, row := range rows {
		late := row.Late
		if disabled[row.Kind] {
			late = 0
		}
		if row.Dead+row.Failing+late == 0 {
			continue
		}
		if found.Level == Healthy {
			found.Level = Degraded
		}
		if row.Dead >= 3 {
			found.Level = Broken
		}
		parts = append(parts, fmt.Sprintf("%s:dead=%d,failing=%d,late=%d", row.Kind, row.Dead, row.Failing, late))
	}
	found.Detail = plain(strings.Join(parts, " "))
	return found
}

// ask runs one question alone, read-only and with a short time.
func (l Looker) ask(ctx context.Context, module string, check Check, now time.Time) Finding {
	found := Finding{Module: module, Signal: check.Name, Level: Unknown, Says: check.Says}
	budget := questionTimeout + time.Second
	if check.EachCompany {
		budget = eachCompanyBudget + time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	err := pgx.BeginTxFunc(ctx, l.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('statement_timeout', $1, true)", fmt.Sprint(questionTimeout.Milliseconds())); err != nil {
			return err
		}
		if check.Count != "" {
			rows, err := count(ctx, tx, check)
			if err != nil {
				return err
			}
			found.Level, found.Detail = Healthy, fmt.Sprintf("rows=%d", rows)
			if rows > 0 {
				found.Level = check.Level
			}
			return nil
		}
		var last pgtype.Timestamptz
		if err := tx.QueryRow(ctx, check.Last).Scan(&last); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		found.Level = Healthy
		if last.Valid {
			age := now.Sub(last.Time)
			found.Detail = fmt.Sprintf("age_minutes=%d limit_minutes=%d", int64(age.Minutes()), int64(check.Limit.Minutes()))
			if age > check.Limit {
				found.Level = check.Level
			}
		}
		return nil
	})
	if err != nil {
		found.Level, found.Detail = Unknown, "code="+errorCode(err)
	}
	return found
}

// count asks once, or once inside each company. When the companies are too many
// for the time of one question, the look says that it does not know.
func count(ctx context.Context, tx pgx.Tx, check Check) (total int64, err error) {
	if !check.EachCompany {
		err = tx.QueryRow(ctx, check.Count).Scan(&total)
		return total, err
	}
	rows, err := tx.Query(ctx, "SELECT org_id::text FROM org_platform_index ORDER BY org_id")
	if err != nil {
		return 0, err
	}
	companies, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	for start := 0; start < len(companies); start += eachCompanyBatch {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		chunk := companies[start:min(start+eachCompanyBatch, len(companies))]
		batch := &pgx.Batch{}
		for _, company := range chunk {
			batch.Queue("SELECT set_config('anpfuel.org_id', $1, true)", company)
			batch.Queue(check.Count)
		}
		br := tx.SendBatch(ctx, batch)
		for range chunk {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return 0, err
			}
			var one int64
			if err := br.QueryRow().Scan(&one); err != nil {
				_ = br.Close()
				return 0, err
			}
			total += one
		}
		if err := br.Close(); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// errorCode names a fault without its text, which can hold values of a row.
func errorCode(err error) string {
	var state interface{ SQLState() string }
	switch {
	case errors.As(err, &state):
		return plain("sql_" + state.SQLState())
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "unavailable"
	}
}

// plain keeps what the detail may hold.
func plain(text string) string {
	text = strings.Map(func(r rune) rune {
		if r < 128 && (r == ' ' || strings.ContainsRune(".,:;%=_/-", r) || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
			return r
		}
		return '-'
	}, text)
	return text[:min(len(text), 200)]
}

// Run looks every minute at what is due, alone in its goroutine: the other work
// of the worker is part of what it watches.
func (l Looker) Run(ctx context.Context, failed func(context.Context, error)) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	quiet := false
	for {
		round, cancel := context.WithTimeout(ctx, 50*time.Second)
		err := l.Look(round)
		cancel()
		if err != nil && ctx.Err() == nil && !quiet {
			failed(ctx, err)
		}
		quiet = err != nil
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
