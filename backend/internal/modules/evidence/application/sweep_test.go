package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

// fakeSweepStore scripts inventory per method and records every marker,
// so repeated runs prove convergence instead of double work.
type fakeSweepStore struct {
	idle        []domain.SessionRef
	stuck       []domain.SessionRef
	cands       []domain.SessionRef
	finals      []domain.ObjectRef
	overdue     []domain.ObjectRef
	expired     []string
	qdel        []string
	fdel        []string
	purged      int64
	failExpire  error
	health      IntakeHealth
	healthErr   error
	liveUploads map[string]bool
	unused      int64
	failUnused  error
	failStuck   map[string]error
	// overdueOriginals scripts the SEC05-A originals audit.
	overdueOriginals []domain.SessionRef
}

func (f *fakeSweepStore) ReleaseUnusedReservations(context.Context, time.Time, int) (int64, error) {
	return f.unused, f.failUnused
}

func (f *fakeSweepStore) ExpireIdleSessions(_ context.Context, _ time.Time, batch int) ([]domain.SessionRef, error) {
	if f.failExpire != nil {
		return nil, f.failExpire
	}
	// SEC05-B: honor the batch like the bounded SQL inventory, so
	// catch-up throughput is measurable run over run.
	n := len(f.idle)
	if n > batch {
		n = batch
	}
	out := f.idle[:n]
	f.idle = f.idle[n:]
	f.cands = append(f.cands, out...)
	return out, nil
}

func (f *fakeSweepStore) ListStuckVerifying(_ context.Context, _ time.Time, batch int) ([]domain.SessionRef, error) {
	n := min(len(f.stuck), batch)
	out := f.stuck[:n]
	f.stuck = f.stuck[n:]
	f.cands = append(f.cands, out...)
	return out, nil
}

func (f *fakeSweepStore) ExpireStuckSession(_ context.Context, id string, _ time.Time) error {
	if err := f.failStuck[id]; err != nil {
		return err
	}
	f.expired = append(f.expired, id)
	return nil
}

func (f *fakeSweepStore) MarkQuarantineDeleted(_ context.Context, id string) error {
	f.qdel = append(f.qdel, id)
	return nil
}

func (f *fakeSweepStore) QuarantineCandidates(_ context.Context, _ time.Time, batch int) ([]domain.SessionRef, error) {
	n := min(len(f.cands), batch)
	out := f.cands[:n]
	f.cands = f.cands[n:]
	return out, nil
}

func (f *fakeSweepStore) StaleFinalCandidates(_ context.Context, _ time.Time, batch int) ([]domain.ObjectRef, error) {
	// SEC05-B: honor the batch like the bounded SQL inventory.
	n := len(f.finals)
	if n > batch {
		n = batch
	}
	out := f.finals[:n]
	f.finals = f.finals[n:]
	return out, nil
}

func (f *fakeSweepStore) OverdueFinals(_ context.Context, cutoff time.Time, batch int) ([]domain.ObjectRef, error) {
	// SEC05-B: mirror the SQL semantics — unprocessed past-deadline
	// finals read overdue — plus explicitly scripted rows, oldest
	// first, bounded. Catch-up runs watch the derived backlog drain.
	seen := map[string]bool{}
	var out []domain.ObjectRef
	for _, o := range f.overdue {
		if seen[o.ID] {
			continue
		}
		seen[o.ID] = true
		out = append(out, o)
	}
	for _, o := range f.finals {
		if seen[o.ID] || !o.ReceivedOrCreated().Before(cutoff) {
			continue
		}
		seen[o.ID] = true
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ReceivedOrCreated().Before(out[j].ReceivedOrCreated())
	})
	if len(out) > batch {
		out = out[:batch]
	}
	return out, nil
}

func (f *fakeSweepStore) OverdueOriginals(_ context.Context, _ time.Time, _ int) ([]domain.SessionRef, error) {
	return f.overdueOriginals, nil
}

func (f *fakeSweepStore) MarkFinalDeleted(_ context.Context, id string) error {
	f.fdel = append(f.fdel, id)
	return nil
}

func (f *fakeSweepStore) PurgeObjectsBefore(_ context.Context, _ time.Time) (int64, error) {
	return f.purged, nil
}

func (f *fakeSweepStore) IntakeHealth(_ context.Context, _, _ time.Time) (IntakeHealth, error) {
	return f.health, f.healthErr
}

type fakeSweepJobs struct {
	live map[string]bool
}

func (f *fakeSweepJobs) HasLiveJob(_ context.Context, sessionID string) (bool, error) {
	return f.live[sessionID], nil
}

type fakeSweepStorage struct {
	keys map[string]bool
	fail map[string]bool
}

func (f *fakeSweepStorage) DeleteQuarantine(_ context.Context, key string) error {
	if f.fail[key] {
		return errors.New("storage down")
	}
	if !f.keys[key] {
		return errors.New("storage: missing key")
	}
	delete(f.keys, key)
	return nil
}

func (f *fakeSweepStorage) DeleteFinal(_ context.Context, key string) error {
	return f.DeleteQuarantine(context.Background(), key)
}

func sweepDeps(store *fakeSweepStore) SweepDeps {
	return SweepDeps{
		Clock: func() time.Time { return time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC) },
		Batch: 100,
		Store: store,
		Jobs:  &fakeSweepJobs{live: map[string]bool{}},
		Storage: &fakeSweepStorage{
			keys: map[string]bool{"q/a": true, "q/b": true, "q/c": true, "f/old": true},
			fail: map[string]bool{},
		},
	}
}

func ref(id, key string) domain.SessionRef {
	return domain.SessionRef{ID: id, QuarantineKey: key, Status: domain.StateIssued, CreatedAt: time.Now()}
}

func TestSweepExpiresIdleAndDeletesQuarantine(t *testing.T) {
	store := &fakeSweepStore{idle: []domain.SessionRef{ref("s1", "q/a"), ref("s2", "q/b")}}
	deps := sweepDeps(store)
	rep, err := Sweep(context.Background(), deps)
	if err != nil {
		t.Fatalf("sweep = %v", err)
	}
	if rep.ExpiredSessions != 2 || rep.QuarantinesDeleted != 2 {
		t.Errorf("report = %+v", rep)
	}
	if len(store.expired) != 0 {
		t.Errorf("idle path must not use stuck expiry: %v", store.expired)
	}
	// Repeated runs converge: inventory is empty, nothing re-deletes.
	rep, err = Sweep(context.Background(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ExpiredSessions+rep.QuarantinesDeleted+rep.FinalsDeleted != 0 || rep.ObjectsPurged != 0 {
		t.Errorf("repeat report = %+v, want zero work", rep)
	}
}

func TestSweepReportsUnusedReservationsWithoutStorageCalls(t *testing.T) {
	store := &fakeSweepStore{unused: 3}
	deps := sweepDeps(store)
	rep, err := Sweep(context.Background(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ExpiredSessions != 3 || rep.QuarantinesDeleted != 3 || len(deps.Storage.(*fakeSweepStorage).keys) != 4 {
		t.Fatalf("report = %+v", rep)
	}
	store.failUnused = errors.New("db down")
	if _, err := Sweep(context.Background(), deps); err == nil {
		t.Fatal("a failed release counted as a healthy pass")
	}
}

func TestSweepExpiresStuckDespiteQueuedJobAndProtectsLiveUpload(t *testing.T) {
	// A queued job cannot extend retention. Expiry closes admission while
	// an actual admitted source upload remains protected from deletion.
	store := &fakeSweepStore{stuck: []domain.SessionRef{ref("s9", "q/c")}, liveUploads: map[string]bool{"s9": true}}
	deps := sweepDeps(store)
	deps.Jobs = &fakeSweepJobs{live: map[string]bool{"s9": true}}
	rep, err := Sweep(context.Background(), deps)
	if err != nil {
		t.Fatalf("sweep = %v", err)
	}
	if rep.SkippedActive != 1 || rep.ExpiredSessions != 1 || rep.QuarantinesDeleted != 0 {
		t.Errorf("report = %+v", rep)
	}
	if len(store.expired) != 1 || len(store.qdel) != 0 {
		t.Errorf("live upload incorrectly deleted: %v %v", store.expired, store.qdel)
	}
}

// A session may leave VERIFYING between the inventory and its expiry. That is no
// failure: the pass goes on to the other sessions and to the originals.
func TestSweepSkipsASessionThatLeftVerifying(t *testing.T) {
	store := &fakeSweepStore{
		stuck:     []domain.SessionRef{ref("s1", "q/a"), ref("s2", "q/b")},
		failStuck: map[string]error{"s1": fmt.Errorf("expire: %w", domain.ErrBadTransition)},
	}
	rep, err := Sweep(context.Background(), sweepDeps(store))
	if err != nil {
		t.Errorf("sweep = %v", err)
	}
	if rep.ExpiredSessions != 1 || rep.SkippedActive != 1 || rep.QuarantinesDeleted != 2 || len(store.expired) != 1 || store.expired[0] != "s2" {
		t.Errorf("report = %+v, expired %v, want one session skipped and both originals deleted", rep, store.expired)
	}
	store = &fakeSweepStore{stuck: []domain.SessionRef{ref("s1", "q/a")}, failStuck: map[string]error{"s1": errors.New("synthetic unavailable")}}
	if _, err := Sweep(context.Background(), sweepDeps(store)); err == nil {
		t.Error("another expiry failure was ignored")
	}
}

func TestSweepExpiresStuckWithoutJob(t *testing.T) {
	store := &fakeSweepStore{stuck: []domain.SessionRef{ref("s9", "q/c")}}
	deps := sweepDeps(store)
	rep, err := Sweep(context.Background(), deps)
	if err != nil {
		t.Fatalf("sweep = %v", err)
	}
	if rep.ExpiredSessions != 1 || rep.QuarantinesDeleted != 1 {
		t.Errorf("report = %+v", rep)
	}
	if len(store.expired) != 1 || store.expired[0] != "s9" {
		t.Errorf("expired = %v", store.expired)
	}
}

func TestSweepDeletesTerminalQuarantines(t *testing.T) {
	store := &fakeSweepStore{cands: []domain.SessionRef{
		{ID: "r1", QuarantineKey: "q/a", Status: domain.StateReady},
		{ID: "r2", QuarantineKey: "q/b", Status: domain.StateRejected},
	}}
	deps := sweepDeps(store)
	rep, err := Sweep(context.Background(), deps)
	if err != nil {
		t.Fatalf("sweep = %v", err)
	}
	if rep.QuarantinesDeleted != 2 || len(store.qdel) != 2 {
		t.Errorf("report = %+v qdel = %v", rep, store.qdel)
	}
}

func TestSweepContinuesPastStorageErrors(t *testing.T) {
	// A failing object delete is counted and retried next run; the rest
	// of the sweep still completes in this one.
	store := &fakeSweepStore{cands: []domain.SessionRef{
		{ID: "r1", QuarantineKey: "q/a", Status: domain.StateReady},
		{ID: "r2", QuarantineKey: "q/b", Status: domain.StateReady},
	}}
	deps := sweepDeps(store)
	deps.Storage.(*fakeSweepStorage).fail["q/a"] = true
	rep, err := Sweep(context.Background(), deps)
	if err == nil {
		t.Fatal("partial storage failure was acknowledged")
	}
	if rep.QuarantinesDeleted != 1 || rep.StorageErrors != 1 {
		t.Errorf("report = %+v", rep)
	}
	if len(store.qdel) != 1 || store.qdel[0] != "r2" {
		t.Errorf("qdel = %v", store.qdel)
	}
}

func TestFinalDuePolicy(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	old := func() domain.ObjectRef {
		return domain.ObjectRef{
			ID: "o", FinalKey: "f/old",
			CreatedAt:  now.Add(-25 * time.Hour),
			ReceivedAt: now.Add(-25 * time.Hour),
		}
	}
	if !FinalDue(old(), now) {
		t.Error("25-hour copy not due")
	}
	young := old()
	young.ReceivedAt = now.Add(-23 * time.Hour)
	if FinalDue(young, now) {
		t.Error("23-hour copy due early")
	}
	atDeadline := old()
	atDeadline.ReceivedAt = now.Add(-CopyRetention)
	if !FinalDue(atDeadline, now) {
		t.Error("copy exactly at deadline not due")
	}
	// Reviewed extensions no longer move photo bytes (M01): a
	// 25-hour copy with a +5-day extension is still due.
	extended := old()
	extended.HasExtension = true
	extended.ExtendedUntil = now.Add(5 * 24 * time.Hour)
	if !FinalDue(extended, now) {
		t.Error("extension must not delay photo bytes")
	}
	// First receipt wins over creation: backfilled rows use
	// created_at, forward rows use received_at.
	backfilled := old()
	backfilled.ReceivedAt = time.Time{}
	if !FinalDue(backfilled, now) {
		t.Error("backfilled row must fall back to created_at")
	}
}

func TestSweepDeletesStaleFinalsAndPurgesHashes(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	store := &fakeSweepStore{
		finals: []domain.ObjectRef{
			{
				ID: "o1", FinalKey: "f/old",
				CreatedAt:  now.Add(-25 * time.Hour),
				ReceivedAt: now.Add(-25 * time.Hour),
			},
		},
		purged: 3,
	}
	deps := sweepDeps(store)
	rep, err := Sweep(context.Background(), deps)
	if err != nil {
		t.Fatalf("sweep = %v", err)
	}
	if rep.FinalsDeleted != 1 || len(store.fdel) != 1 || store.fdel[0] != "o1" {
		t.Errorf("report = %+v fdel = %v", rep, store.fdel)
	}
	if rep.ObjectsPurged != 3 {
		t.Errorf("purged = %+v", rep)
	}
}

func TestAuditOverdueSignalsFailingPolicy(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	store := &fakeSweepStore{overdue: []domain.ObjectRef{
		{ID: "o1", FinalKey: "f/a", ReceivedAt: now.Add(-30 * time.Hour)},
		{ID: "o2", FinalKey: "f/b", ReceivedAt: now.Add(-26 * time.Hour)},
	}}
	rep, err := AuditOverdue(context.Background(), store, now, 100)
	if err != nil {
		t.Fatalf("audit = %v", err)
	}
	if rep.Count != 2 {
		t.Errorf("count = %+v", rep)
	}
	if !rep.Oldest.Equal(now.Add(-30 * time.Hour)) {
		t.Errorf("oldest = %+v", rep)
	}
	empty, err := AuditOverdue(context.Background(), &fakeSweepStore{}, now, 100)
	if err != nil || empty.Count != 0 {
		t.Errorf("empty ledger must audit healthy zero, got %+v %v", empty, err)
	}
	if _, err := AuditOverdue(context.Background(), &fakeSweepStore{}, now, 0); err == nil {
		t.Error("zero batch accepted")
	}
}

func TestSweepFailsFastOnDBError(t *testing.T) {
	store := &fakeSweepStore{failExpire: errors.New("db down")}
	if _, err := Sweep(context.Background(), sweepDeps(store)); err == nil {
		t.Error("db failure accepted")
	}
}

func TestSweepRejectsBadBatch(t *testing.T) {
	deps := sweepDeps(&fakeSweepStore{})
	deps.Batch = 0
	if _, err := Sweep(context.Background(), deps); err == nil {
		t.Error("zero batch accepted")
	}
}

func (f *fakeSweepStore) CanDeleteQuarantine(_ context.Context, id string) (bool, error) {
	return !f.liveUploads[id], nil
}
func TestSweepCannotAcknowledgeLiveUpload(t *testing.T) {
	store := &fakeSweepStore{idle: []domain.SessionRef{ref("inflight", "q/a")}, liveUploads: map[string]bool{"inflight": true}}
	deps := sweepDeps(store)
	rep, err := Sweep(context.Background(), deps)
	if err != nil || rep.SkippedActive != 1 || rep.QuarantinesDeleted != 0 || len(store.qdel) != 0 {
		t.Fatal("live writer deletion acknowledged", rep, err)
	}
	if !deps.Storage.(*fakeSweepStorage).keys["q/a"] {
		t.Fatal("live upload bytes deleted")
	}
}

func (f *fakeSweepStore) ReconcileFinalOutputs(context.Context, time.Time, int, func(context.Context, string) error) (FinalCleanupReport, error) {
	return FinalCleanupReport{}, nil
}
func (f *fakeSweepStore) DeleteFinalCopy(ctx context.Context, id, key string, _ time.Time, del func(context.Context, string) error) (bool, error) {
	if err := del(ctx, key); err != nil {
		return false, err
	}
	return true, f.MarkFinalDeleted(ctx, id)
}
