package modulehealth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	queries "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/modulehealth"
)

// ModuleState is one module of the page.
type ModuleState struct {
	Module string `json:"module"`
	Label  string `json:"label"`
	Level  Level  `json:"level"`
	// Declared is false for a module without a contract of its own.
	Declared bool          `json:"declared"`
	Answered int64         `json:"answered"`
	Failed   int64         `json:"failed"`
	Refused  int64         `json:"refused"`
	Slow     int64         `json:"slow"`
	Signals  []SignalState `json:"signals"`
}

// SignalState is the last look at one signal.
type SignalState struct {
	Signal   string    `json:"signal"`
	Says     string    `json:"says,omitempty"`
	Rule     string    `json:"rule,omitempty"`
	Level    Level     `json:"level"`
	Look     Level     `json:"look"`
	Detail   string    `json:"detail"`
	LookedAt time.Time `json:"looked_at"`
}

// Incident is one line of the history.
type Incident struct {
	Module   string     `json:"module"`
	Label    string     `json:"label"`
	Signal   string     `json:"signal"`
	Says     string     `json:"says,omitempty"`
	Level    Level      `json:"level"`
	Detail   string     `json:"detail"`
	Revision string     `json:"revision"`
	OpenedAt time.Time  `json:"opened_at"`
	ClosedAt *time.Time `json:"closed_at"`
}

// Overview is what the page shows.
type Overview struct {
	// LookedAt is the newest look; nil while nobody has looked.
	LookedAt  *time.Time    `json:"looked_at"`
	Modules   []ModuleState `json:"modules"`
	Incidents []Incident    `json:"incidents"`
}

const (
	pageWindow = 24 * time.Hour
	// pageIncidents are the closed ones; an open one is always there.
	pageIncidents = 50
)

// ReadOverview joins the contracts with the memory of the looks and the answers
// of the last day.
func ReadOverview(ctx context.Context, pool *pgxpool.Pool, contracts []Contract, now time.Time) (Overview, error) {
	q := queries.New(pool)
	rows, err := q.Signals(ctx)
	if err != nil {
		return Overview{}, err
	}
	samples, err := q.SamplesSince(ctx, at(now.Truncate(bucket).Add(-pageWindow)))
	if err != nil {
		return Overview{}, err
	}
	recent, err := q.RecentIncidents(ctx, pageIncidents)
	if err != nil {
		return Overview{}, err
	}
	view := Overview{Incidents: []Incident{}}
	index := map[string]int{}
	place := func(module, label string, declared bool) *ModuleState {
		i, known := index[module]
		if !known {
			i = len(view.Modules)
			index[module] = i
			view.Modules = append(view.Modules, ModuleState{Module: module, Label: label, Declared: declared, Level: Healthy, Signals: []SignalState{}})
		}
		return &view.Modules[i]
	}
	checks := map[string]Check{}
	for _, contract := range contracts {
		place(contract.Module, contract.Label, true)
		for _, check := range contract.Checks {
			checks[contract.Module+"/"+check.Name] = check
		}
	}
	for _, row := range samples {
		module := place(row.Module, row.Module, false)
		module.Answered, module.Failed, module.Refused, module.Slow = row.Answered, row.Failed, row.Refused, row.Slow
	}
	for _, row := range rows {
		module := place(row.Module, row.Module, false)
		check := checks[row.Module+"/"+row.Signal]
		looked := row.LookedAt.Time.UTC()
		module.Signals = append(module.Signals, SignalState{Signal: row.Signal, Says: check.Says, Rule: check.Rule,
			Level: Level(row.Level), Look: Level(row.Look), Detail: row.Detail, LookedAt: looked})
		if Level(row.Level).rank() > module.Level.rank() {
			module.Level = Level(row.Level)
		}
		if view.LookedAt == nil || looked.After(*view.LookedAt) {
			view.LookedAt = &looked
		}
	}
	for _, row := range recent {
		one := Incident{Module: row.Module, Label: place(row.Module, row.Module, false).Label, Signal: row.Signal,
			Says: checks[row.Module+"/"+row.Signal].Says, Level: Level(row.Level), Detail: row.Detail,
			Revision: row.Revision, OpenedAt: row.OpenedAt.Time.UTC()}
		if row.ClosedAt.Valid {
			closed := row.ClosedAt.Time.UTC()
			one.ClosedAt = &closed
		}
		view.Incidents = append(view.Incidents, one)
	}
	return view, nil
}

// Open lists the open incidents, the broken ones first, and the time of the
// newest look, for the alert evaluator.
func Open(ctx context.Context, pool *pgxpool.Pool) ([]Finding, time.Time, error) {
	q := queries.New(pool)
	rows, err := q.OpenIncidents(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	last, err := q.LastLook(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	open := make([]Finding, 0, len(rows))
	for _, row := range rows {
		open = append(open, Finding{Module: row.Module, Signal: row.Signal, Level: Level(row.Level), Detail: row.Detail})
	}
	return open, last.Time, nil
}

// Blind lists the checks that failed to answer three looks in a row (B-BR-MODULE-10).
func Blind(ctx context.Context, pool *pgxpool.Pool) ([]Finding, error) {
	rows, err := queries.New(pool).BlindSignals(ctx, blindToTell)
	if err != nil {
		return nil, err
	}
	out := make([]Finding, 0, len(rows))
	for _, row := range rows {
		out = append(out, Finding{Module: row.Module, Signal: row.Signal, Level: Unknown})
	}
	return out, nil
}
