package adapters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/defense"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

// Refusals of the area Defesa.
var (
	ErrNotFound = errors.New("defense: not found")
	ErrStale    = errors.New("defense: the settings changed meanwhile")
	ErrState    = errors.New("defense: the state does not accept this")
)

// Server is one process as the owner sees it. Fresh is false when it stopped
// reporting (B-BR-DEF-19), and Ended says that it did so on purpose: its
// measures ended with it.
type Server struct {
	ID         string          `json:"id"`
	Server     string          `json:"server"`
	Fresh      bool            `json:"fresh"`
	Ended      bool            `json:"ended"`
	StartedAt  time.Time       `json:"started_at"`
	ReportedAt time.Time       `json:"reported_at"`
	Mode       string          `json:"mode"`
	Why        string          `json:"why"`
	Revision   int64           `json:"revision"`
	Status     domain.Snapshot `json:"status"`
}

// Diagnosis is the guess of a provider. Its confidence stays out: nobody has
// measured what it is worth.
type Diagnosis struct {
	State    string     `json:"state"`
	At       *time.Time `json:"at"`
	Provider string     `json:"provider"`
	Cause    string     `json:"cause"`
	Advice   string     `json:"advice"`
	Failure  string     `json:"failure"`
}

// Incident is one incident as the owner sees it.
type Incident struct {
	ID          string           `json:"id"`
	InstanceID  string           `json:"instance_id"`
	Server      string           `json:"server"`
	Rule        string           `json:"rule"`
	CanSlow     bool             `json:"can_slow"`
	Severity    string           `json:"severity"`
	OpenedAt    time.Time        `json:"opened_at"`
	LastAt      time.Time        `json:"last_at"`
	ClosedAt    *time.Time       `json:"closed_at"`
	CloseReason string           `json:"close_reason"`
	Reopened    int32            `json:"reopened"`
	Count       int32            `json:"count"`
	Limit       int32            `json:"limit"`
	Minutes     int16            `json:"minutes"`
	Clients     int32            `json:"clients"`
	LimitHit    bool             `json:"limit_hit"`
	Regions     map[string]int   `json:"regions"`
	Suspects    []domain.Suspect `json:"suspects"`
	AI          Diagnosis        `json:"ai"`
	Verdict     string           `json:"verdict"`
}

// Spent is what one provider cost.
type Spent struct {
	application.ProviderState
	TodayUSD   float64 `json:"today_usd"`
	MonthUSD   float64 `json:"month_usd"`
	CallsToday int64   `json:"calls_today"`
	Halted     bool    `json:"halted"`
}

// Worker is the part that sends notices and asks the providers.
type Worker struct {
	Fresh      bool       `json:"fresh"`
	ReportedAt *time.Time `json:"reported_at"`
	Notices    bool       `json:"notices"`
	Providers  []Spent    `json:"providers"`
}

// Answer is what one process did with an order.
type Answer struct {
	Server string `json:"server"`
	Result string `json:"result"`
}

// SentOrder is a recent order of the owner. Result is for the tests of the
// worker and Answers for the processes of the API.
type SentOrder struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"`
	InstanceID string    `json:"instance_id"`
	IncidentID string    `json:"incident_id"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Result     string    `json:"result"`
	Answers    []Answer  `json:"answers"`
}

// Tally counts the verdicts of two weeks.
type Tally struct {
	Real        int64 `json:"real"`
	FalseAlarms int64 `json:"false_alarms"`
	Unjudged    int64 `json:"unjudged"`
}

// Chosen is the choice of the owner.
type Chosen struct {
	Mode      string    `json:"mode"`
	AI        bool      `json:"ai"`
	Revision  int64     `json:"revision"`
	ChangedAt time.Time `json:"changed_at"`
	ChangedBy string    `json:"changed_by"`
}

// Overview is the first screen.
type Overview struct {
	Now      time.Time   `json:"now"`
	Settings Chosen      `json:"settings"`
	Servers  []Server    `json:"servers"`
	Worker   Worker      `json:"worker"`
	Open     []Incident  `json:"open"`
	Orders   []SentOrder `json:"orders"`
	Tally    Tally       `json:"tally"`
}

func when(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	utc := t.Time.UTC()
	return &utc
}

func dollars(micro int64) float64 { return float64(micro) / 1e6 }

// Overview reads the first screen in one snapshot.
func (s Store) Overview(ctx context.Context) (Overview, error) {
	var out Overview
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := db.New(tx)
		settings, err := q.CurrentSettings(ctx)
		if err != nil {
			return err
		}
		out = Overview{Now: time.Now().UTC(), Servers: []Server{}, Orders: []SentOrder{},
			Settings: Chosen{Mode: settings.Mode, AI: settings.Ai, Revision: settings.Revision, ChangedAt: settings.ChangedAt.Time.UTC(), ChangedBy: settings.ChangedBy}}
		servers, err := q.Instances(ctx)
		if err != nil {
			return err
		}
		for _, r := range servers {
			p := Server{ID: text(r.ID), Server: r.Server, Fresh: r.Fresh, Ended: r.Ended, StartedAt: r.StartedAt.Time.UTC(), ReportedAt: r.ReportedAt.Time.UTC(), Mode: r.Mode, Why: r.Why, Revision: r.Revision}
			if err := json.Unmarshal(r.Status, &p.Status); err != nil {
				return err
			}
			out.Servers = append(out.Servers, p)
		}
		open, err := q.Incidents(ctx, db.IncidentsParams{OnlyOpen: true, Page: 50})
		if err != nil {
			return err
		}
		if out.Open, err = incidents(open); err != nil {
			return err
		}
		orders, err := q.RecentOrders(ctx)
		if err != nil {
			return err
		}
		for _, r := range orders {
			answers, err := answersOf(r.Answers)
			if err != nil {
				return err
			}
			out.Orders = append(out.Orders, SentOrder{Answers: answers, ID: r.ID, Kind: r.Kind, InstanceID: text(r.InstanceID), IncidentID: text(r.IncidentID), CreatedAt: r.CreatedAt.Time.UTC(),
				ExpiresAt: r.ExpiresAt.Time.UTC(), Result: r.Result})
		}
		tally, err := q.Tally(ctx)
		if err != nil {
			return err
		}
		out.Tally = Tally{Real: tally.Real, FalseAlarms: tally.FalseAlarms, Unjudged: tally.Unjudged}
		out.Worker, err = worker(ctx, q)
		return err
	})
	return out, err
}

// answersOf puts the primary first.
func answersOf(raw []byte) ([]Answer, error) {
	var byProcess map[string]Answer
	if err := json.Unmarshal(raw, &byProcess); err != nil {
		return nil, err
	}
	out := make([]Answer, 0, len(byProcess))
	for _, a := range byProcess {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b Answer) int { return cmp.Or(cmp.Compare(b.Server, a.Server), cmp.Compare(a.Result, b.Result)) })
	return out, nil
}

func worker(ctx context.Context, q *db.Queries) (Worker, error) {
	out := Worker{Providers: []Spent{}}
	row, err := q.Keeper(ctx)
	if ok, err := none(err); err != nil || !ok {
		return out, err // it never ran
	}
	var state application.KeeperState
	if err := json.Unmarshal(row.State, &state); err != nil {
		return out, err
	}
	out.Fresh, out.ReportedAt, out.Notices = row.Fresh, when(row.ReportedAt), state.Notices
	spent, err := q.Spending(ctx)
	if err != nil {
		return out, err
	}
	for _, p := range state.Providers {
		line := Spent{ProviderState: p}
		for _, r := range spent {
			if r.Provider == p.Name {
				line.TodayUSD, line.MonthUSD, line.CallsToday, line.Halted = dollars(r.Today), dollars(r.Month), r.CallsToday, r.Halted
			}
		}
		out.Providers = append(out.Providers, line)
	}
	return out, nil
}

func incidents(rows []db.IncidentsRow) ([]Incident, error) {
	out := make([]Incident, 0, len(rows))
	for _, r := range rows {
		i := Incident{ID: text(r.ID), InstanceID: text(r.InstanceID), Server: r.Server, Rule: r.Rule, CanSlow: domain.Rule(r.Rule).CanSlow(), Severity: severity(r.Severity).String(),
			OpenedAt: r.OpenedAt.Time.UTC(), LastAt: r.LastAt.Time.UTC(), ClosedAt: when(r.ClosedAt), CloseReason: r.CloseReason, Reopened: r.Reopened, Count: r.Highest,
			Limit: r.Threshold, Minutes: r.Minutes, Clients: r.Clients, LimitHit: r.LimitHit, Verdict: r.Verdict,
			AI: Diagnosis{State: r.AiState, At: when(r.AiAt), Provider: r.AiProvider, Cause: r.AiCause, Advice: r.AiAdvice, Failure: r.AiFailure}}
		if err := errors.Join(json.Unmarshal(r.Regions, &i.Regions), json.Unmarshal(r.Suspects, &i.Suspects)); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

// Before is where a further page of incidents starts.
type Before struct {
	At time.Time
	ID string
}

// Incidents lists every incident, the newest first.
func (s Store) Incidents(ctx context.Context, before *Before, limit int) ([]Incident, error) {
	params := db.IncidentsParams{Page: short(limit)}
	if before != nil {
		params.BeforeAt, params.BeforeID = stamp(before.At), uid(before.ID)
	}
	rows, err := s.q().Incidents(ctx, params)
	if err != nil {
		return nil, err
	}
	return incidents(rows)
}

// Incident reads one incident, open or closed.
func (s Store) Incident(ctx context.Context, id string) (Incident, error) {
	rows, err := s.q().Incidents(ctx, db.IncidentsParams{ID: uid(id), Page: 1})
	if err != nil {
		return Incident{}, err
	}
	if len(rows) == 0 {
		return Incident{}, ErrNotFound
	}
	list, err := incidents(rows)
	if err != nil {
		return Incident{}, err
	}
	return list[0], nil
}

// OpenIncidents counts what waits for the owner.
func (s Store) OpenIncidents(ctx context.Context) (int, error) {
	n, err := s.q().OpenIncidents(ctx)
	return int(n), err
}

// Choose stores a new mode. Turning the defence off never fails because the
// screen was old.
func (s Store) Choose(ctx context.Context, tx pgx.Tx, mode domain.Mode, seen int64) (before, after Chosen, err error) {
	q := db.New(tx)
	if before, err = locked(ctx, q); err != nil {
		return before, after, err
	}
	if mode != domain.Off && before.Revision != seen {
		return before, after, ErrStale
	}
	revision, err := q.ChangeMode(ctx, db.ChangeModeParams{Mode: mode.String(), Seen: before.Revision})
	return before, Chosen{Mode: mode.String(), AI: before.AI, Revision: revision}, err
}

// SwitchAI turns the automatic questions on or off and touches nothing else.
func (s Store) SwitchAI(ctx context.Context, tx pgx.Tx, on bool) (before, after Chosen, err error) {
	q := db.New(tx)
	if before, err = locked(ctx, q); err != nil {
		return before, after, err
	}
	return before, Chosen{Mode: before.Mode, AI: on, Revision: before.Revision}, q.ChangeAI(ctx, on)
}

func locked(ctx context.Context, q *db.Queries) (Chosen, error) {
	row, err := q.LockSettings(ctx)
	return Chosen{Mode: row.Mode, AI: row.Ai, Revision: row.Revision}, err
}

func (s Store) order(ctx context.Context, tx pgx.Tx, kind, instance, incident string, refs []string) (int64, error) {
	return db.New(tx).Order(ctx, db.OrderParams{Kind: kind, InstanceID: optional(instance), IncidentID: optional(incident), Refs: append([]string{}, refs...)})
}

// Approve asks the process of an open incident to slow the named clients.
func (s Store) Approve(ctx context.Context, tx pgx.Tx, incident string, refs []string) (int64, error) {
	row, err := db.New(tx).IncidentForChange(ctx, uid(incident))
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if !row.Open || !domain.Rule(row.Rule).CanSlow() {
		return 0, ErrState
	}
	return s.order(ctx, tx, application.OrderApprove, text(row.InstanceID), incident, refs)
}

// Release asks one process to end one measure.
func (s Store) Release(ctx context.Context, tx pgx.Tx, instance, ref string) (int64, error) {
	known, err := db.New(tx).InstanceExists(ctx, uid(instance))
	if err != nil {
		return 0, err
	}
	if !known {
		return 0, ErrNotFound
	}
	return s.order(ctx, tx, application.OrderRelease, instance, "", []string{ref})
}

// Ask stores an order without a target: release everything, or a test.
func (s Store) Ask(ctx context.Context, tx pgx.Tx, kind string) (int64, error) {
	return s.order(ctx, tx, kind, "", "", nil)
}

// Diagnose puts the incident first in the line of the providers.
func (s Store) Diagnose(ctx context.Context, tx pgx.Tx, incident string) error {
	q := db.New(tx)
	if _, err := q.IncidentForChange(ctx, uid(incident)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	n, err := q.WantDiagnosis(ctx, uid(incident))
	if err == nil && n == 0 {
		return ErrState
	}
	return err
}

// Judge stores what the owner says that the incident was.
func (s Store) Judge(ctx context.Context, tx pgx.Tx, incident, verdict string) (before string, err error) {
	q := db.New(tx)
	row, err := q.IncidentForChange(ctx, uid(incident))
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	_, err = q.SetVerdict(ctx, db.SetVerdictParams{ID: uid(incident), Verdict: verdict})
	return row.Verdict, err
}
