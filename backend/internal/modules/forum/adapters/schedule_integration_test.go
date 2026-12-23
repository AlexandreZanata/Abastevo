//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const agendaSource = "11111111-1111-4111-8111-111111111111"

type agendaFixture struct {
	t     *testing.T
	store *Store
	pool  *pgxpool.Pool
	now   time.Time
}

func newAgenda(t *testing.T) *agendaFixture {
	t.Helper()
	store, pool, _ := freshForumStore(t)
	if _, err := pool.Exec(context.Background(), `INSERT INTO forum_sources (id, code, name, kind, origin_url, rights_status, publication_enabled)
		VALUES ($1, 'agenda', 'Equipe Abastevo', 'ABASTEVO', 'https://abastevo.com.br', 'APPROVED', true)`, agendaSource); err != nil {
		t.Fatal(err)
	}
	return &agendaFixture{t: t, store: store, pool: pool, now: time.Now().UTC().Truncate(time.Microsecond)}
}

func (f *agendaFixture) tx(run func(pgx.Tx) error) error {
	return pgx.BeginFunc(context.Background(), f.pool, run)
}

// draft writes one editorial draft that waits for a date.
func (f *agendaFixture) draft(n int, at time.Time) string {
	f.t.Helper()
	ctx, id := context.Background(), fmt.Sprintf("22222222-2222-4222-8222-%012d", n)
	if err := f.tx(func(tx pgx.Tx) error {
		if err := f.store.CreateDraftTx(ctx, tx, &domain.Post{
			ID: id, Kind: domain.KindEditorial, Category: domain.CategoryFuels, Title: fmt.Sprintf("Post %d", n), BodyText: "Texto.",
			SourceID: agendaSource, LocalCreatedAt: f.now, LocalUpdatedAt: f.now, PublicationState: domain.StateDraft,
			Visibility: domain.VisibilityVisible, Revision: 1, CommentsEnabled: true,
		}); err != nil {
			return err
		}
		return f.save(tx, id, at, 1)
	}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *agendaFixture) save(tx pgx.Tx, id string, at time.Time, revision int) error {
	return f.store.SaveScheduleTx(context.Background(), tx, domain.PostSchedule{
		PostID: id, PublishAt: at, ApprovedRevision: revision, Format: domain.FormatArticle, AuditRef: "approval-" + id, UpdatedAt: f.now,
	})
}

func (f *agendaFixture) publisher() application.ScheduledPublisher {
	return application.ScheduledPublisher{Store: f.store, DB: f.pool, Clock: func() time.Time { return f.now }}
}

func (f *agendaFixture) publish() application.DueReport {
	f.t.Helper()
	report, err := f.publisher().PublishDue(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return report
}

func (f *agendaFixture) state(id string) (post, schedule, code string) {
	f.t.Helper()
	if err := f.pool.QueryRow(context.Background(), `SELECT p.publication_state, s.state, COALESCE(s.failure_code, '')
		FROM forum_posts p JOIN forum_post_schedules s ON s.post_id = p.id WHERE p.id = $1`, id).Scan(&post, &schedule, &code); err != nil {
		f.t.Fatal(err)
	}
	return post, schedule, code
}

func (f *agendaFixture) feedRevision() int64 {
	f.t.Helper()
	revision, err := f.store.FeedRevision(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return revision
}

func TestScheduledPostsGoOutAtTheirDateInOrder(t *testing.T) {
	f := newAgenda(t)
	ctx := context.Background()
	later, first, future := f.draft(1, f.now), f.draft(2, f.now.Add(-time.Hour)), f.draft(3, f.now.Add(time.Second))
	firstID, err := mustUUID(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.queries.GetPublicPostByID(ctx, firstID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("a waiting post must stay private: %v", err)
	}
	if report := f.publish(); report.Published != 2 || len(report.Refused) != 0 {
		t.Fatalf("report %+v", report)
	}
	rows, _ := f.pool.Query(ctx, "SELECT id::text FROM forum_posts WHERE publication_state = 'PUBLISHED' ORDER BY first_publication_seq")
	order, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(order) != 2 || order[0] != first || order[1] != later {
		t.Fatalf("order %v, %v", order, err)
	}
	if post, schedule, _ := f.state(future); post != "DRAFT" || schedule != "SCHEDULED" {
		t.Fatalf("future post: %s %s", post, schedule)
	}
	if _, err := f.store.queries.GetPublicPostByID(ctx, firstID); err != nil {
		t.Fatalf("public read: %v", err)
	}
	var actor, ref, reason string
	if err := f.pool.QueryRow(ctx, "SELECT actor_kind, admin_audit_ref, reason_code FROM forum_changes WHERE target_id = $1 AND action = 'PUBLISH'", first).Scan(&actor, &ref, &reason); err != nil {
		t.Fatal(err)
	}
	if actor != "SYSTEM" || ref != "approval-"+first || reason != "editorial_schedule" {
		t.Fatalf("change record: %s %s %s", actor, ref, reason)
	}
	// A restart runs the same minute again.
	before := f.feedRevision()
	if report := f.publish(); report.Published != 0 || f.feedRevision() != before {
		t.Fatalf("second run published again: %+v", report)
	}
}

func TestTwoWorkersPublishEachPostOnce(t *testing.T) {
	f := newAgenda(t)
	const posts = 12
	for n := 1; n <= posts; n++ {
		f.draft(n, f.now.Add(-time.Duration(n)*time.Minute))
	}
	before := f.feedRevision()
	var wait sync.WaitGroup
	reports, failures := make([]application.DueReport, 4), make([]error, 4)
	for worker := range reports {
		wait.Go(func() { reports[worker], failures[worker] = f.publisher().PublishDue(context.Background()) })
	}
	wait.Wait()
	total := 0
	for worker := range reports {
		if failures[worker] != nil || len(reports[worker].Refused) != 0 {
			t.Fatalf("worker %d: %+v %v", worker, reports[worker], failures[worker])
		}
		total += reports[worker].Published
	}
	if total != posts || f.feedRevision() != before+posts {
		t.Fatalf("published %d, feed moved %d", total, f.feedRevision()-before)
	}
}

// Every step of a publication uses the connection of its transaction. A second
// one would leave workers that share a small pool waiting for each other.
func TestAPublicationNeedsOnlyOneConnection(t *testing.T) {
	f := newAgenda(t)
	config := f.pool.Config()
	config.MaxConns, config.MinConns = 1, 0
	single, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer single.Close()
	f.draft(1, f.now)
	publisher := f.publisher()
	publisher.Store, publisher.DB = NewStore(single), single
	if report, err := publisher.PublishDue(context.Background()); err != nil || report.Published != 1 {
		t.Fatalf("%+v %v", report, err)
	}
}

func TestARefusedPostIsMarkedAndNeverHoldsTheOthers(t *testing.T) {
	f := newAgenda(t)
	ctx := context.Background()
	edited, good := f.draft(1, f.now.Add(-2*time.Minute)), f.draft(2, f.now.Add(-time.Minute))
	if err := f.tx(func(tx pgx.Tx) error {
		post, err := f.store.GetPostForUpdateTx(ctx, tx, edited)
		if err != nil {
			return err
		}
		post.Title = "Texto que ninguém aprovou"
		return f.store.UpdateEditorialTx(ctx, tx, post, 1)
	}); err != nil {
		t.Fatal(err)
	}
	if report := f.publish(); report.Published != 1 || report.Refused[edited] != "revision-mismatch" {
		t.Fatalf("report %+v", report)
	}
	if post, schedule, code := f.state(edited); post != "DRAFT" || schedule != "FAILED" || code != "revision-mismatch" {
		t.Fatalf("edited: %s %s %s", post, schedule, code)
	}
	if post, schedule, _ := f.state(good); post != "PUBLISHED" || schedule != "PUBLISHED" {
		t.Fatalf("good: %s %s", post, schedule)
	}
	// The new text goes out after somebody approves it.
	if err := f.tx(func(tx pgx.Tx) error { return f.save(tx, edited, f.now, 2) }); err != nil {
		t.Fatal(err)
	}
	if report := f.publish(); report.Published != 1 {
		t.Fatalf("approved again: %+v", report)
	}
}

func TestLostRightsStopThePublicationWithoutATrace(t *testing.T) {
	f := newAgenda(t)
	id, before := f.draft(1, f.now), f.feedRevision()
	if _, err := f.pool.Exec(context.Background(), "UPDATE forum_sources SET publication_enabled = false WHERE id = $1", agendaSource); err != nil {
		t.Fatal(err)
	}
	if report := f.publish(); report.Refused[id] != "missing-rights" {
		t.Fatalf("report %+v", report)
	}
	if post, schedule, _ := f.state(id); post != "DRAFT" || schedule != "FAILED" || f.feedRevision() != before {
		t.Fatalf("%s %s, feed %d → %d", post, schedule, before, f.feedRevision())
	}
}

// bulletin turns a draft of the agenda into a bulletin that replaces another.
func (f *agendaFixture) bulletin(id, group, replaces string) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE forum_posts SET kind = 'BULLETIN', bulletin_key = id::text, bulletin_group_key = $2,
		bulletin_provenance = '{}', supersedes_post_id = NULLIF($3, '')::uuid WHERE id = $1`, id, group, replaces); err != nil {
		f.t.Fatal(err)
	}
}

func TestABulletinOfAnotherGroupIsRefusedBeforeAnyWrite(t *testing.T) {
	f := newAgenda(t)
	old := f.draft(1, f.now.Add(-time.Hour))
	f.bulletin(old, "gasoline", "")
	f.publish()
	wrong, before := f.draft(2, f.now), f.feedRevision()
	f.bulletin(wrong, "ethanol", old)
	if report := f.publish(); report.Published != 0 || report.Refused[wrong] != "invalid-transition" {
		t.Fatalf("report %+v", report)
	}
	if post, schedule, _ := f.state(wrong); post != "DRAFT" || schedule != "FAILED" || f.feedRevision() != before {
		t.Fatalf("a refusal left a trace: %s %s, feed %d → %d", post, schedule, before, f.feedRevision())
	}
}

// Somebody hides the bulletin that the agenda is about to replace. Both take
// the post before the feed, so neither is chosen as the victim of a deadlock.
func TestReplacingABulletinWhileSomebodyHidesIt(t *testing.T) {
	f := newAgenda(t)
	ctx := context.Background()
	old := f.draft(1, f.now.Add(-time.Hour))
	f.bulletin(old, "gasoline", "")
	f.publish()
	f.bulletin(f.draft(2, f.now), "gasoline", old)
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := f.store.GetPostForUpdateTx(ctx, tx, old); err != nil {
		t.Fatal(err)
	}
	type result struct {
		report application.DueReport
		err    error
	}
	done := make(chan result, 1)
	go func() {
		report, err := f.publisher().PublishDue(ctx)
		done <- result{report, err}
	}()
	f.waitForALock()
	if _, err := f.store.BumpFeedRevisionTx(ctx, tx, f.now); err != nil {
		t.Fatalf("hiding lost: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-done; got.err != nil || got.report.Published != 1 {
		t.Fatalf("publication lost: %+v %v", got.report, got.err)
	}
}

func (f *agendaFixture) waitForALock() {
	f.t.Helper()
	for range 400 {
		var waiting bool
		if err := f.pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			f.t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatal("nothing waits for the locked post")
}

func TestPostsThatKeepFailingNeverHideTheLaterOnes(t *testing.T) {
	f := newAgenda(t)
	const broken = 25
	for n := 1; n <= broken; n++ {
		f.draft(n, f.now.Add(-time.Hour))
	}
	last := f.draft(broken+1, f.now)
	publisher := f.publisher()
	publisher.Store = brokenPosts{f.store, last}
	if report, err := publisher.PublishDue(context.Background()); err == nil || report.Published != 1 {
		t.Fatalf("%+v %v", report, err)
	}
	if post, _, _ := f.state(last); post != "PUBLISHED" {
		t.Fatalf("the later post waits behind the others: %s", post)
	}
}

// brokenPosts publishes only one post; the others meet a server error.
type brokenPosts struct {
	*Store
	good string
}

func (s brokenPosts) PublishEditorialTx(ctx context.Context, tx pgx.Tx, id string, at time.Time, seq int64) error {
	if id != s.good {
		return errors.New("disk full")
	}
	return s.Store.PublishEditorialTx(ctx, tx, id, at, seq)
}

// staleDue answers with the list the worker read before somebody acted.
type staleDue struct {
	*Store
	ids []string
}

func (s staleDue) ListDueSchedules(context.Context, time.Time, int) ([]string, error) {
	return s.ids, nil
}

func TestADateMovedOrCancelledAfterTheListingWins(t *testing.T) {
	f := newAgenda(t)
	ctx := context.Background()
	moved, cancelled := f.draft(1, f.now.Add(time.Hour)), f.draft(2, f.now)
	if err := f.tx(func(tx pgx.Tx) error {
		removed, err := f.store.DeleteOpenScheduleTx(ctx, tx, cancelled)
		if err == nil && !removed {
			err = errors.New("nothing cancelled")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	publisher := f.publisher()
	publisher.Store = staleDue{f.store, []string{moved, cancelled}}
	report, err := publisher.PublishDue(ctx)
	if err != nil || report.Published != 0 || len(report.Refused) != 0 {
		t.Fatalf("%+v %v", report, err)
	}
}

// brokenSource cannot read the source of one post.
type brokenSource struct {
	*Store
	fail bool
}

func (s brokenSource) GetSourceTx(ctx context.Context, tx pgx.Tx, id string) (*domain.Source, error) {
	if s.fail {
		return nil, errors.New("connection reset")
	}
	return s.Store.GetSourceTx(ctx, tx, id)
}

func TestAnOutageKeepsTheDateForTheNextMinute(t *testing.T) {
	f := newAgenda(t)
	id := f.draft(1, f.now)
	publisher := f.publisher()
	publisher.Store = brokenSource{f.store, true}
	if report, err := publisher.PublishDue(context.Background()); err == nil || report.Published != 0 {
		t.Fatalf("%+v %v", report, err)
	}
	if post, schedule, code := f.state(id); post != "DRAFT" || schedule != "SCHEDULED" || code != "" {
		t.Fatalf("%s %s %s", post, schedule, code)
	}
	if report := f.publish(); report.Published != 1 {
		t.Fatalf("next minute: %+v", report)
	}
}

func TestAgendaListsOpenPostsByDateAndTheLatestPublished(t *testing.T) {
	f := newAgenda(t)
	ctx := context.Background()
	f.draft(1, f.now.Add(-time.Hour))
	f.draft(2, f.now)
	f.publish()
	last, next := f.draft(3, f.now.Add(48*time.Hour)), f.draft(4, f.now.Add(time.Hour))
	open, err := f.store.ListAgenda(ctx, false, 10)
	if err != nil || len(open) != 2 || open[0].PostID != next || open[1].PostID != last || open[0].State != domain.ScheduleWaiting || open[0].Revision != 1 {
		t.Fatalf("open %+v %v", open, err)
	}
	published, err := f.store.ListAgenda(ctx, true, 1)
	if err != nil || len(published) != 1 || published[0].Title != "Post 2" || published[0].PublishedAt == nil {
		t.Fatalf("published %+v %v", published, err)
	}
	if err := f.tx(func(tx pgx.Tx) error {
		open, err := f.store.CountOpenSchedulesTx(ctx, tx, next)
		if err == nil && open != 1 {
			err = fmt.Errorf("open besides this one: %d", open)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
