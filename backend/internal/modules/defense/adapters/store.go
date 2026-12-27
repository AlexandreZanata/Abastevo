// Package adapters keeps the defence in PostgreSQL. Nothing here has a field
// for an address, an account or a text of a request (B-BR-DEF-11, -12).
package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/defense"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

// Store is the primary database.
type Store struct{ Pool *pgxpool.Pool }

var (
	_ application.WatchStore  = Store{}
	_ application.KeeperStore = Store{}
)

func (s Store) q() *db.Queries { return db.New(s.Pool) }

func uid(text string) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(text) // an unreadable identifier matches no row
	return id
}

func optional(text string) pgtype.UUID {
	if text == "" {
		return pgtype.UUID{}
	}
	return uid(text)
}

func text(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return id.String()
}

func stamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

func short(n int) int32 { return int32(min(max(n, 0), 1<<31-1)) } //nolint:gosec // bounded here

// Settings implements both ports.
func (s Store) Settings(ctx context.Context) (application.Settings, error) {
	row, err := s.q().CurrentSettings(ctx)
	if err != nil {
		return application.Settings{}, err
	}
	mode, ok := domain.ParseMode(row.Mode)
	if !ok {
		return application.Settings{}, errors.New("defense: unknown mode")
	}
	return application.Settings{Mode: mode, AI: row.Ai, Revision: row.Revision, ChangedAt: row.ChangedAt.Time, ChangedBy: row.ChangedBy}, nil
}

// Orders implements application.WatchStore.
func (s Store) Orders(ctx context.Context, instance string, after int64) ([]application.Order, error) {
	rows, err := s.q().OrdersFor(ctx, db.OrdersForParams{After: after, InstanceID: uid(instance)})
	out := make([]application.Order, 0, len(rows))
	for _, r := range rows {
		out = append(out, application.Order{ID: r.ID, Kind: r.Kind, Incident: text(r.IncidentID), Refs: r.Refs})
	}
	return out, err
}

// AnswerOrder implements application.WatchStore.
func (s Store) AnswerOrder(ctx context.Context, order int64, instance, server, result string) error {
	return s.q().AnswerOrder(ctx, db.AnswerOrderParams{ID: order, InstanceID: instance, Server: server, Result: result})
}

// SaveIncident implements application.WatchStore.
func (s Store) SaveIncident(ctx context.Context, instance, server string, i domain.Incident) error {
	regions, err := json.Marshal(i.Regions)
	if err != nil {
		return err
	}
	suspects, err := json.Marshal(append([]domain.Suspect{}, i.Suspects...))
	if err != nil {
		return err
	}
	return s.q().SaveIncident(ctx, db.SaveIncidentParams{
		ID: uid(i.ID), InstanceID: uid(instance), Server: server, Rule: string(i.Rule), Severity: int16(i.Severity), OpenedAt: stamp(i.Opened),
		LastAt: stamp(i.Last), ClosedAt: stamp(i.Closed), CloseReason: i.Reason, Reopened: short(i.Reopened), Highest: short(i.Count),
		Threshold: short(i.Limit), Minutes: int16(short(i.Minutes)), Clients: short(i.Clients), LimitHit: i.LimitHit, Regions: regions, Suspects: suspects, //nolint:gosec // the policy allows 60
	})
}

// Report implements application.WatchStore.
func (s Store) Report(ctx context.Context, r application.Report) error {
	status, err := json.Marshal(r.Status)
	if err != nil {
		return err
	}
	return s.q().ReportInstance(ctx, db.ReportInstanceParams{ID: uid(r.Instance), Server: r.Server, StartedAt: stamp(r.Started), Mode: r.Mode.String(),
		Why: r.Why, Revision: r.Revision, Status: status})
}

// StopEverywhere implements application.WatchStore.
func (s Store) StopEverywhere(ctx context.Context) (int64, error) { return s.q().StopFromServer(ctx) }

// Leave implements application.WatchStore. The worker then closes what the
// process left open.
func (s Store) Leave(ctx context.Context, instance string) error {
	return s.q().InstanceLeft(ctx, uid(instance))
}

// Standby reports whether this database only follows another one.
func (s Store) Standby(ctx context.Context) (bool, error) {
	var standby bool
	err := s.Pool.QueryRow(ctx, "SELECT pg_is_in_recovery()").Scan(&standby)
	return standby, err
}

// CloseOrphans implements application.KeeperStore.
func (s Store) CloseOrphans(ctx context.Context) error {
	_, err := s.q().CloseOrphans(ctx)
	return err
}

// none turns an absent row into false.
func none(err error) (bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ChangeToNotice implements application.KeeperStore.
func (s Store) ChangeToNotice(ctx context.Context) (application.Settings, bool, error) {
	row, err := s.q().ChangeToNotice(ctx)
	ok, err := none(err)
	mode, _ := domain.ParseMode(row.Mode)
	return application.Settings{Mode: mode, Revision: row.Revision, ChangedBy: row.ChangedBy}, ok, err
}

// NoticedChange implements application.KeeperStore.
func (s Store) NoticedChange(ctx context.Context, revision int64) error {
	return s.q().NoticedChange(ctx, revision)
}

// ClaimUrgent implements application.KeeperStore.
func (s Store) ClaimUrgent(ctx context.Context) ([]application.UrgentIncident, error) {
	rows, err := s.q().ClaimUrgent(ctx)
	out := make([]application.UrgentIncident, 0, len(rows))
	for _, r := range rows {
		out = append(out, application.UrgentIncident{ID: text(r.ID), Rule: domain.Rule(r.Rule), Severity: severity(r.Severity), Server: r.Server, LimitHit: r.LimitHit})
	}
	return out, err
}

func severity(n int16) domain.Severity { return domain.Severity(min(max(n, 0), 3)) } //nolint:gosec // bounded here

// Noticed implements application.KeeperStore.
func (s Store) Noticed(ctx context.Context, incident string, level domain.Severity, limit bool) error {
	return s.q().Noticed(ctx, db.NoticedParams{ID: uid(incident), Severity: int16(level), LimitHit: limit})
}

// ClaimDigest implements application.KeeperStore.
func (s Store) ClaimDigest(ctx context.Context) ([]application.UrgentIncident, error) {
	_, err := s.q().ClaimDigest(ctx)
	if ok, err := none(err); err != nil || !ok {
		return nil, err
	}
	rows, err := s.q().DigestIncidents(ctx)
	out := make([]application.UrgentIncident, 0, len(rows))
	for _, r := range rows {
		out = append(out, application.UrgentIncident{ID: text(r.ID), Rule: domain.Rule(r.Rule), Severity: domain.Medium})
	}
	return out, err
}

// DigestFailed implements application.KeeperStore.
func (s Store) DigestFailed(ctx context.Context) error { return s.q().DigestFailed(ctx) }

// ClaimSilent implements application.KeeperStore.
func (s Store) ClaimSilent(ctx context.Context) ([]application.SilentProcess, error) {
	rows, err := s.q().ClaimSilent(ctx)
	out := make([]application.SilentProcess, 0, len(rows))
	for _, r := range rows {
		out = append(out, application.SilentProcess{ID: text(r.ID), Server: r.Server})
	}
	return out, err
}

// SilenceNotNoticed implements application.KeeperStore.
func (s Store) SilenceNotNoticed(ctx context.Context, process string) error {
	return s.q().SilenceNotNoticed(ctx, uid(process))
}

// ClaimTest implements application.KeeperStore.
func (s Store) ClaimTest(ctx context.Context, kind string) (int64, bool, error) {
	id, err := s.q().ClaimTest(ctx, kind)
	ok, err := none(err)
	return id, ok, err
}

// FinishTest implements application.KeeperStore.
func (s Store) FinishTest(ctx context.Context, order int64, result string) error {
	return s.q().FinishTest(ctx, db.FinishTestParams{ID: order, Result: result})
}

// brazil is the clock of the public, which has no summer time since 2019.
var brazil = time.FixedZone("BRT", -3*60*60)

// ClaimQuestion implements application.KeeperStore. The facts hold nothing but
// numbers, times and entries of closed lists.
func (s Store) ClaimQuestion(ctx context.Context, automatic bool) (application.Question, bool, error) {
	row, err := s.q().ClaimQuestion(ctx, automatic)
	if ok, err := none(err); err != nil || !ok {
		return application.Question{}, false, err
	}
	around, err := s.q().CaseSurroundings(ctx, db.CaseSurroundingsParams{ID: row.ID, InstanceID: row.InstanceID})
	if err != nil {
		return application.Question{}, false, err
	}
	rule := domain.Rule(row.Rule)
	local := row.OpenedAt.Time.In(brazil)
	facts := application.Case{
		Rule: row.Rule, Meaning: application.Meaning(rule), Severity: severity(row.Severity).String(),
		TimesOver: application.TimesOver(int(row.Highest), int(row.Threshold)), Clients: int(row.Clients), States: states(row.Regions),
		OpenMinutes: int(row.LastAt.Time.Sub(row.OpenedAt.Time).Minutes()), Reopened: int(row.Reopened), LimitReached: row.LimitHit,
		OtherRules: around.OtherRules, LocalHour: local.Hour(), Weekday: local.Weekday().String(),
	}
	var status domain.Snapshot
	if json.Unmarshal(around.Status, &status) == nil {
		facts.LastHour = application.SumTenMinutes(status.Minutes)
	}
	return application.Question{ID: text(row.ID), Owner: row.ByOwner, Facts: facts}, true, nil
}

// states keeps only the codes of the region table.
func states(raw []byte) map[string]int {
	var all map[string]int
	_ = json.Unmarshal(raw, &all)
	out := map[string]int{}
	for name, n := range all {
		if slices.Contains(regionCodes, name) {
			out[name] += n
		} else {
			out["unknown"] += n
		}
	}
	return out
}

var regionCodes = []string{"AC", "AL", "AM", "AP", "BA", "CE", "DF", "ES", "GO", "MA", "MG", "MS", "MT", "PA", "PB", "PE", "PI", "PR", "RJ", "RN", "RO", "RR", "RS",
	"SC", "SE", "SP", "TO"}

// Answered implements application.KeeperStore.
func (s Store) Answered(ctx context.Context, incident, provider string, a domain.Answer) error {
	return s.q().Answered(ctx, db.AnsweredParams{ID: uid(incident), Provider: provider, Cause: a.Cause, Advice: a.Advice, Confidence: int16(a.Confidence)}) //nolint:gosec // 0 to 100
}

// NotAnswered implements application.KeeperStore.
func (s Store) NotAnswered(ctx context.Context, incident, failure string) error {
	return s.q().NotAnswered(ctx, db.NotAnsweredParams{ID: uid(incident), Failure: failure})
}

// GiveUp implements application.KeeperStore.
func (s Store) GiveUp(ctx context.Context) error {
	return errors.Join(s.q().GiveUpQuestions(ctx), s.q().GiveUpTests(ctx))
}

// Reserve implements application.KeeperStore.
func (s Store) Reserve(ctx context.Context, r application.Reservation) (time.Time, bool, error) {
	if err := s.q().OpenSpendingDay(ctx, r.Provider); err != nil {
		return time.Time{}, false, err
	}
	day, err := s.q().ReserveSpending(ctx, db.ReserveSpendingParams{Provider: r.Provider, Worst: r.WorstMicro, Daily: r.DailyMicro, Monthly: r.MonthlyMicro, MostCalls: short(r.Calls)})
	ok, err := none(err)
	return day.Time, ok, err
}

// Settle implements application.KeeperStore.
func (s Store) Settle(ctx context.Context, provider string, day time.Time, correction int64) error {
	return s.q().SettleSpending(ctx, db.SettleSpendingParams{Provider: provider, Day: pgtype.Date{Time: day, Valid: true}, Correction: correction})
}

// Working implements application.KeeperStore.
func (s Store) Working(ctx context.Context, state application.KeeperState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.q().ReportKeeper(ctx, raw)
}

// Purge implements application.KeeperStore.
func (s Store) Purge(ctx context.Context) error {
	q := s.q()
	return errors.Join(q.PurgeIncidents(ctx), q.PurgeInstances(ctx), q.PurgeOrders(ctx), q.PurgeSpending(ctx))
}
