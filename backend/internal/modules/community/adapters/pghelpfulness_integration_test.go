//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	identitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	modadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	modapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moddomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

var helpfulIDSeq atomic.Int64

func helpfulVoteID() string {
	return fmt.Sprintf("e6c74c23-63db-4c24-a2e5-408cb23d%04d", helpfulIDSeq.Add(1)%10000)
}

func helpfulPorts(hs *HelpfulnessStore) application.HelpfulnessPorts {
	return application.HelpfulnessPorts{
		Clock:        time.Now,
		NewID:        func() (string, error) { return helpfulVoteID(), nil },
		CheckAccount: func(_ context.Context, _ string) error { return nil },
		CheckQuota:   func(_ context.Context, _, _ string) (time.Duration, error) { return 0, nil },
		Store:        hs,
	}
}

func helpfulCaller(ref string) application.Caller {
	return application.Caller{ContributorID: ref, Fingerprint: "fp", KeyID: "k", Token: "tok-" + ref}
}

// helpfulAuthorCaller impersonates the key that authored the seeded
// observation (observations carry caller.Token as contributor_ref).
func helpfulAuthorCaller() application.Caller {
	return application.Caller{ContributorID: "author-acct", Fingerprint: "fp", KeyID: "k", Token: "ref-1"}
}

// validatedHelpfulTarget seeds one VALIDATED observation (latest decision
// sequence 2) and returns its ID.
func validatedHelpfulTarget(t *testing.T, s *Store, stationID, submission string) string {
	t.Helper()
	obs := validatedFixture(t, s, stationID, submission)
	return obs.ID
}

func liveHelpfulnessRows(t *testing.T, pool poolQueryer, obsID string, seq int64) (helpful, notHelpful, rows int64) {
	t.Helper()
	err := pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FILTER (WHERE choice='HELPFUL'), COUNT(*) FILTER (WHERE choice='NOT_HELPFUL'), COUNT(*)
		 FROM community_helpfulness_votes WHERE observation_id=$1 AND decision_sequence=$2 AND deleted_at IS NULL`,
		obsID, seq).Scan(&helpful, &notHelpful, &rows)
	if err != nil {
		t.Fatal(err)
	}
	return helpful, notHelpful, rows
}

type poolQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func TestHelpfulnessConcurrentCastsAgree(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-1")

	const voters = 20
	var wg sync.WaitGroup
	errs := make(chan error, voters)
	for i := 0; i < voters; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ref := fmt.Sprintf("voter-%02d", i)
			_, err := application.Cast(ctx, helpfulPorts(hs), helpfulCaller(ref), application.CastDTO{
				ObservationID: obsID, DecisionSequence: 2,
				Choice: domain.ChoiceHelpful, ClientSubmissionID: fmt.Sprintf("sub-%02d", i),
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent cast: %v", err)
	}
	h, n, rows := liveHelpfulnessRows(t, pool, obsID, 2)
	if h != voters || n != 0 || rows != voters {
		t.Fatalf("live rows = %d/%d over %d rows, want %d/0 over %d", h, n, rows, voters, voters)
	}
	tally, found, err := hs.Tally(ctx, obsID, 2)
	if err != nil || !found {
		t.Fatalf("tally: %v found=%v", err, found)
	}
	if tally.Helpful != voters || tally.NotHelpful != 0 {
		t.Fatalf("stored tally = %+v, want %d/0", tally, voters)
	}
	rebuilt, err := hs.RebuildTally(ctx, obsID, 2)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if rebuilt != tally {
		t.Fatalf("rebuilt %+v != stored %+v", rebuilt, tally)
	}
}

func TestHelpfulnessConcurrentFlipsKeepOneRow(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-2")
	ports := helpfulPorts(hs)
	caller := helpfulCaller("voter-solo")
	dto := application.CastDTO{ObservationID: obsID, DecisionSequence: 2, Choice: domain.ChoiceHelpful, ClientSubmissionID: "sub-solo"}
	if _, err := application.Cast(ctx, ports, caller, dto); err != nil {
		t.Fatal(err)
	}
	const flips = 10
	var wg sync.WaitGroup
	errs := make(chan error, flips)
	for i := 0; i < flips; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			choice := domain.ChoiceNotHelpful
			if i%2 == 0 {
				choice = domain.ChoiceHelpful
			}
			_, err := application.Cast(ctx, ports, caller, application.CastDTO{
				ObservationID: obsID, DecisionSequence: 2,
				Choice: choice, ClientSubmissionID: fmt.Sprintf("flip-%d", i),
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent flip: %v", err)
	}
	h, n, rows := liveHelpfulnessRows(t, pool, obsID, 2)
	if rows != 1 || h+n != 1 {
		t.Fatalf("flips must keep one live row with exact totals, got %d/%d over %d rows", h, n, rows)
	}
	tally, _, err := hs.Tally(ctx, obsID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if tally.Helpful != h || tally.NotHelpful != n {
		t.Fatalf("stored tally %+v disagrees with live rows %d/%d", tally, h, n)
	}
}

func TestHelpfulnessConcurrentRemovalsIdempotent(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-3")
	ports := helpfulPorts(hs)
	for i := 0; i < 5; i++ {
		ref := fmt.Sprintf("voter-rm-%d", i)
		if _, err := application.Cast(ctx, ports, helpfulCaller(ref), application.CastDTO{
			ObservationID: obsID, DecisionSequence: 2,
			Choice: domain.ChoiceHelpful, ClientSubmissionID: fmt.Sprintf("rm-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ref := fmt.Sprintf("voter-rm-%d", i%5)
			if err := application.Remove(ctx, ports, helpfulCaller(ref), obsID, 2); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent remove: %v", err)
	}
	h, n, rows := liveHelpfulnessRows(t, pool, obsID, 2)
	if h != 0 || n != 0 || rows != 0 {
		t.Fatalf("removals must leave zero totals, got %d/%d over %d rows", h, n, rows)
	}
	if err := application.Remove(ctx, ports, helpfulCaller("voter-absent"), obsID, 2); err != nil {
		t.Fatalf("absent remove must converge as no-op success: %v", err)
	}
}

func TestHelpfulnessRetryAfterSuccessReplays(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-4")
	ports := helpfulPorts(hs)
	caller := helpfulCaller("voter-retry")
	dto := application.CastDTO{ObservationID: obsID, DecisionSequence: 2, Choice: domain.ChoiceHelpful, ClientSubmissionID: "sub-retry"}
	first, err := application.Cast(ctx, ports, caller, dto)
	if err != nil {
		t.Fatal(err)
	}
	// Crash after commit: the client never saw the ack and retries with
	// the same submission identity.
	second, err := application.Cast(ctx, ports, caller, dto)
	if err != nil {
		t.Fatal(err)
	}
	if second.Created || !second.Replayed || second.VoteID != first.VoteID {
		t.Fatalf("retry must replay the committed vote: %+v", second)
	}
	if second.Tally.Helpful != 1 || second.Tally.NotHelpful != 0 {
		t.Fatalf("retry must not inflate totals: %+v", second.Tally)
	}
}

// A submission key answers only for the live vote it recorded.
func TestHelpfulnessReplayChecksPayloadAndTombstone(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-replay-1")
	other := validatedHelpfulTarget(t, s, stationID, "help-replay-2")
	ports := helpfulPorts(hs)
	caller := helpfulCaller("voter-replay")
	dto := application.CastDTO{ObservationID: obsID, DecisionSequence: 2, Choice: domain.ChoiceHelpful, ClientSubmissionID: "k"}
	first, err := application.Cast(ctx, ports, caller, dto)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := application.Cast(ctx, ports, caller, dto); err != nil || !again.Replayed || again.VoteID != first.VoteID {
		t.Fatalf("the identical command must replay: %+v (%v)", again, err)
	}
	conflict := func(name string, observationID string, sequence int64, choice domain.Choice) {
		t.Helper()
		_, _, err := hs.CastVote(ctx, domain.StoredVote{
			ID: helpfulVoteID(), ContributorRef: caller.Token, ObservationID: observationID,
			DecisionSequence: sequence, Choice: choice, ClientSubmissionID: "k", CreatedAt: time.Now(),
		})
		if !errors.Is(err, application.ErrConflict) {
			t.Errorf("%s: want a conflict, got %v", name, err)
		}
	}
	conflict("another choice", obsID, 2, domain.ChoiceNotHelpful)
	conflict("another target", other, 2, domain.ChoiceHelpful)
	conflict("another revision", obsID, 3, domain.ChoiceHelpful)
	if helpful, notHelpful, rows := liveHelpfulnessRows(t, pool, obsID, 2); helpful != 1 || notHelpful != 0 || rows != 1 {
		t.Errorf("conflicts changed the vote: %d/%d in %d rows", helpful, notHelpful, rows)
	}
	if err := application.Remove(ctx, ports, caller, obsID, 2); err != nil {
		t.Fatal(err)
	}
	conflict("a removed vote", obsID, 2, domain.ChoiceHelpful)
	if tally, _, err := hs.Tally(ctx, obsID, 2); err != nil || tally.Helpful != 0 || tally.NotHelpful != 0 {
		t.Errorf("a used key changed the tally: %+v (%v)", tally, err)
	}
	dto.ClientSubmissionID = "k-2"
	if res, err := application.Cast(ctx, ports, caller, dto); err != nil || !res.Created || res.Tally.Helpful != 1 {
		t.Errorf("a new key must vote again: %+v (%v)", res, err)
	}
}

func TestHelpfulnessSubmissionScopedPerContributor(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-5")
	ports := helpfulPorts(hs)
	// Voter B replays voter A's submission identity: it must open a
	// separate vote, never converge onto (or read) A's row.
	if _, err := application.Cast(ctx, ports, helpfulCaller("voter-a"), application.CastDTO{
		ObservationID: obsID, DecisionSequence: 2,
		Choice: domain.ChoiceHelpful, ClientSubmissionID: "sub-shared",
	}); err != nil {
		t.Fatal(err)
	}
	res, err := application.Cast(ctx, ports, helpfulCaller("voter-b"), application.CastDTO{
		ObservationID: obsID, DecisionSequence: 2,
		Choice: domain.ChoiceNotHelpful, ClientSubmissionID: "sub-shared",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created || res.MyChoice != domain.ChoiceNotHelpful {
		t.Fatalf("foreign submission must not converge: %+v", res)
	}
	if res.Tally.Helpful != 1 || res.Tally.NotHelpful != 1 {
		t.Fatalf("tally must count both owners: %+v", res.Tally)
	}
}

func TestHelpfulnessRebuildRepairsCorruptTally(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-6")
	ports := helpfulPorts(hs)
	for i := 0; i < 3; i++ {
		if _, err := application.Cast(ctx, ports, helpfulCaller(fmt.Sprintf("voter-c-%d", i)), application.CastDTO{
			ObservationID: obsID, DecisionSequence: 2,
			Choice: domain.ChoiceHelpful, ClientSubmissionID: fmt.Sprintf("c-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE community_helpfulness_tallies SET helpful=999, not_helpful=999 WHERE observation_id=$1`, obsID); err != nil {
		t.Fatal(err)
	}
	rebuilt, err := hs.RebuildTally(ctx, obsID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt.Helpful != 3 || rebuilt.NotHelpful != 0 {
		t.Fatalf("rebuild must restore exact counts, got %+v", rebuilt)
	}
	stored, found, err := hs.Tally(ctx, obsID, 2)
	if err != nil || !found || stored != rebuilt {
		t.Fatalf("stored tally must equal rebuild: %+v found=%v err=%v", stored, found, err)
	}
}

func TestHelpfulnessTargetOwnershipAndEligibility(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-7")

	if _, err := hs.Target(ctx, "00000000-0000-0000-0000-000000000000"); err == nil {
		t.Fatal("unknown target must fail")
	}
	got, err := hs.Target(ctx, obsID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AuthorRef != "ref-1" || !got.Eligible() || got.LatestSequence != 2 {
		t.Fatalf("target must resolve author, eligibility and sequence: %+v", got)
	}
	for _, caller := range []application.Caller{helpfulAuthorCaller(), helpfulCaller("other"), {}} {
		tally, err := application.TallyFor(ctx, helpfulPorts(hs), caller, obsID, 2)
		if err != nil || tally.OwnContribution != (caller.Token == got.AuthorRef) {
			t.Fatalf("unexpected ownership overlay: %+v, err=%v", tally, err)
		}
	}
	// A forged caller cannot become the author: the stored author stays
	// ref-1, so application self-vote logic keeps refusing the owner.
	if _, err := application.Cast(ctx, helpfulPorts(hs), helpfulAuthorCaller(), application.CastDTO{
		ObservationID: obsID, DecisionSequence: 2,
		Choice: domain.ChoiceHelpful, ClientSubmissionID: "sub-forge",
	}); err != domain.ErrSelfVote {
		t.Fatalf("owner vote must refuse with ErrSelfVote, got %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE community_observations SET hidden_at=now() WHERE id=$1`, obsID); err != nil {
		t.Fatal(err)
	}
	hidden, err := hs.Target(ctx, obsID)
	if err != nil {
		t.Fatal(err)
	}
	if hidden.Eligible() {
		t.Fatal("hidden target must resolve ineligible")
	}
}

func TestHelpfulnessEraseTombstonesAndAllowsRecast(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-8")
	ports := helpfulPorts(hs)
	for i := 0; i < 2; i++ {
		if _, err := application.Cast(ctx, ports, helpfulCaller(fmt.Sprintf("voter-e-%d", i)), application.CastDTO{
			ObservationID: obsID, DecisionSequence: 2,
			Choice: domain.ChoiceHelpful, ClientSubmissionID: fmt.Sprintf("e-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	_, n, _, err := s.EraseContributor(ctx, "tok-voter-e-0", "erased-voter-e-0", nil)
	if err != nil || n != 1 {
		t.Fatalf("erase must tombstone one live vote, got %d (%v)", n, err)
	}
	if tally, _, err := hs.Tally(ctx, obsID, 2); err != nil || tally.Helpful != 1 {
		t.Fatalf("erase must leave an exact tally, got %+v (%v)", tally, err)
	}
	rebuilt, err := hs.RebuildTally(ctx, obsID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt.Helpful != 1 {
		t.Fatalf("tally after erase must be 1, got %+v", rebuilt)
	}
	// Restore path: the erased contributor may vote again afterwards.
	res, err := application.Cast(ctx, ports, helpfulCaller("voter-e-0"), application.CastDTO{
		ObservationID: obsID, DecisionSequence: 2,
		Choice: domain.ChoiceNotHelpful, ClientSubmissionID: "e-recast",
	})
	if err != nil || !res.Created {
		t.Fatalf("recast after erase must insert: %+v (%v)", res, err)
	}
	if res.Tally.Helpful != 1 || res.Tally.NotHelpful != 1 {
		t.Fatalf("tally after recast must be 1/1: %+v", res.Tally)
	}
}

func freshPre054DB(t *testing.T, adminDSN string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("helpful_upgrade_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		admin, err := pgx.Connect(ctx, adminDSN)
		if err != nil {
			t.Errorf("admin connect for drop: %v", err)
			return
		}
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	u, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func TestHelpfulnessUpgradePreservesFacts(t *testing.T) {
	adminDSN := testDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	previous := fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Rehearse the actual predecessor. Later migrations such as the
	// mission price projection depend on 000054's visibility columns.
	const helpfulness = "000054_community_helpfulness.sql"
	for _, name := range files {
		if name >= helpfulness {
			continue
		}
		data, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		previous[name] = &fstest.MapFile{Data: data}
	}
	dsn := freshPre054DB(t, adminDSN)
	if _, err := migratetest.Apply(ctx, dsn, previous); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO directory_stations(id,display_name,state,municipality_code) VALUES ('00000000-0000-0000-0000-000000000002','Upgrade station','MT','5107925')`); err != nil {
		t.Fatal(err)
	}
	upgrade, err := fs.ReadFile(dbmigrations.Files, helpfulness)
	if err != nil {
		t.Fatal(err)
	}
	previous[helpfulness] = &fstest.MapFile{Data: upgrade}
	applied, err := migratetest.Apply(ctx, dsn, previous)
	if err != nil || len(applied) != 1 || applied[0] != "000054" {
		t.Fatalf("upgrade %v %v", applied, err)
	}
	var tables int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename IN ('community_helpfulness_votes','community_helpfulness_tallies')`).Scan(&tables); err != nil || tables != 2 {
		t.Fatalf("tables %d %v", tables, err)
	}
	var cols int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='community_observations' AND column_name IN ('hidden_at','deleted_at')`).Scan(&cols); err != nil || cols != 2 {
		t.Fatalf("visibility columns %d %v", cols, err)
	}
	if _, err := migratetest.Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	var preserved bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT FROM directory_stations
		WHERE id='00000000-0000-0000-0000-000000000002' AND display_name='Upgrade station')`).Scan(&preserved); err != nil || !preserved {
		t.Fatal("upgrade lost the existing station", err)
	}
	again, err := migratetest.Apply(ctx, dsn, dbmigrations.Files)
	if err != nil || len(again) != 0 {
		t.Fatalf("replay %v %v", again, err)
	}
}

func TestHelpfulnessQueriesStayNonDestructive(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime caller unavailable")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "db", "queries", "community", "helpfulness.sql"))
	if err != nil {
		t.Fatalf("read owned queries: %v", err)
	}
	upper := strings.ToUpper(string(raw))
	for _, verb := range []string{"DELETE FROM", "TRUNCATE", "DROP ", "ALTER "} {
		if strings.Contains(upper, verb) {
			t.Errorf("destructive statement present: %s", verb)
		}
	}
}

func TestHelpfulnessQuotaExhaustionDeniesWithHonestRetry(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obsID := validatedHelpfulTarget(t, s, stationID, "help-sub-quota")

	policy := identitydomain.QuotaPolicy{
		Version: 99,
		Ops: map[string]identitydomain.OperationQuota{
			identitydomain.OperationWrite: {Limit: 3, Window: time.Hour},
		},
	}
	limiter := identityadapters.NewLimiter(pool, policy)
	ports := helpfulPorts(hs)
	ports.CheckQuota = func(ctx context.Context, subject, operation string) (time.Duration, error) {
		retryAfter, err := limiter.Check(ctx, subject, operation)
		if err != nil {
			var denied *identityadapters.QuotaError
			if errors.As(err, &denied) {
				return denied.RetryAfter, &application.QuotaDeniedError{RetryAfter: denied.RetryAfter}
			}
			return 0, err
		}
		return retryAfter, nil
	}
	// One shared fingerprint (kiosk NAT-style): three distinct accounts
	// consume the capped budget, the fourth is denied before mutation.
	for i := 0; i < 3; i++ {
		ref := fmt.Sprintf("voter-q-%d", i)
		caller := application.Caller{ContributorID: ref, Fingerprint: "fp-shared", KeyID: "k", Token: "tok-" + ref}
		dto := application.CastDTO{
			ObservationID: obsID, DecisionSequence: 2,
			Choice: domain.ChoiceHelpful, ClientSubmissionID: fmt.Sprintf("q-%d", i),
		}
		if _, err := application.Cast(ctx, ports, caller, dto); err != nil {
			t.Fatalf("budgeted cast %d must succeed: %v", i, err)
		}
	}
	deniedCaller := application.Caller{ContributorID: "voter-q-9", Fingerprint: "fp-shared", KeyID: "k", Token: "tok-voter-q-9"}
	_, err := application.Cast(ctx, ports, deniedCaller, application.CastDTO{
		ObservationID: obsID, DecisionSequence: 2,
		Choice: domain.ChoiceHelpful, ClientSubmissionID: "q-9",
	})
	var denied *application.QuotaDeniedError
	if !errors.As(err, &denied) {
		t.Fatalf("exhausted budget must deny with QuotaDeniedError, got %v", err)
	}
	if denied.RetryAfter <= 0 || denied.RetryAfter > time.Hour {
		t.Fatalf("RetryAfter must be honest within the window, got %v", denied.RetryAfter)
	}
	tally, _, err := hs.Tally(ctx, obsID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if tally.Helpful != 3 || tally.NotHelpful != 0 {
		t.Fatalf("denied vote must never mutate: %+v", tally)
	}
}

func TestContributionInvalidationRemovesEligibilityKeepsAudit(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obs := validatedFixture(t, s, stationID, "help-mod-1")
	ports := helpfulPorts(hs)
	voter := helpfulCaller("voter-mod")
	if _, err := application.Cast(ctx, ports, voter, application.CastDTO{
		ObservationID: obs.ID, DecisionSequence: 2,
		Choice: domain.ChoiceHelpful, ClientSubmissionID: "mod-vote-1",
	}); err != nil {
		t.Fatalf("pre-hide vote must succeed: %v", err)
	}

	// A contribution report queues through the append-only pipeline
	// with the frozen reason set and converges per target.
	modStore := modadapters.NewStore(pool)
	opened, err := modapp.Open(ctx, modapp.Ports{
		Clock: time.Now,
		NewID: func() (string, error) { return helpfulVoteID(), nil },
		Store: modStore,
	}, modapp.OpenDTO{
		TargetType: moddomain.TargetContribution, TargetID: obs.ID,
		Reason: moddomain.ContributionReasonSpam,
	})
	if err != nil {
		t.Fatalf("open contribution case: %v", err)
	}
	var kinds []string
	acted, err := modapp.Act(ctx, modapp.ActPorts{
		Clock:                 time.Now,
		NewID:                 func() (string, error) { return helpfulVoteID(), nil },
		Store:                 modStore,
		InvalidateObservation: s.InvalidateTx,
		EnqueueJob: func(_ context.Context, _ pgx.Tx, kind string, payload []byte, _ string) error {
			kinds = append(kinds, kind)
			_ = payload
			return nil
		},
	}, modapp.Caller{OperatorID: "op-1"}, modapp.ActDTO{
		CaseID: opened.CaseID, Action: moddomain.ActionInvalidate, Reason: moddomain.ContributionReasonSpam,
	})
	if err != nil {
		t.Fatalf("invalidate: %v", err)
	}
	if acted.ToStatus != moddomain.StatusResolved || len(kinds) != 1 || kinds[0] != "community-consensus" {
		t.Fatalf("act = %+v kinds = %v", acted, kinds)
	}
	// The operator transaction already applied the audited decision.
	target, err := hs.Target(ctx, obs.ID)
	if err != nil {
		t.Fatal(err)
	}
	if target.Eligible() {
		t.Fatal("invalidated contribution must resolve ineligible")
	}
	if _, err := application.Cast(ctx, ports, helpfulCaller("voter-mod-2"), application.CastDTO{
		ObservationID: obs.ID, DecisionSequence: 3,
		Choice: domain.ChoiceHelpful, ClientSubmissionID: "mod-vote-2",
	}); err != application.ErrIneligibleTarget {
		t.Fatalf("post-hide cast = %v, want ErrIneligibleTarget", err)
	}
	if _, err := application.TallyFor(ctx, ports, voter, obs.ID, 2); err != application.ErrIneligibleTarget {
		t.Fatalf("post-hide tally = %v, want ErrIneligibleTarget", err)
	}
	// Audit and aggregates stay exact: the pre-hide vote row and its
	// tally survive, frozen at 1/0.
	h, n, rows := liveHelpfulnessRows(t, pool, obs.ID, 2)
	if h != 1 || n != 0 || rows != 1 {
		t.Fatalf("audit rows = %d/%d over %d, want 1/0 over 1", h, n, rows)
	}
	rebuilt, err := hs.RebuildTally(ctx, obs.ID, 2)
	if err != nil || rebuilt.Helpful != 1 || rebuilt.NotHelpful != 0 {
		t.Fatalf("aggregate = %+v %v, want 1/0", rebuilt, err)
	}
}

func TestHelpfulnessLeavesProjectionsRatingsAnchorsUntouched(t *testing.T) {
	s, pool, stationID := freshStore(t)
	hs := NewHelpfulnessStore(pool)
	ctx := context.Background()
	obs := validatedFixture(t, s, stationID, "help-iso-1")

	// A saved projection, one rating stat row and projection inputs
	// form the frozen world helpfulness must never move.
	anchorAt := time.Date(2026, 9, 30, 11, 0, 0, 0, time.UTC)
	next := time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC)
	cutoff := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	if err := s.SaveProjection(ctx, projectionKey(), priceResult(), obs.ID, anchorAt, cutoff, &next, "consensus-v1"); err != nil {
		t.Fatalf("save projection: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO feedback_rating_stats (station_id, product, ratings_count, stars_sum)
		VALUES ($1, 'GASOLINE_REGULAR', 4, 18)`, stationID); err != nil {
		t.Fatalf("seed ratings: %v", err)
	}
	snapshot := func() string {
		var out strings.Builder
		for _, q := range []string{
			`SELECT station_id::text, fuel_product, unit, amount_milli_brl, availability, confidence, projection_version FROM community_current_prices ORDER BY 1, 2`,
			`SELECT station_id::text, product, ratings_count, stars_sum FROM feedback_rating_stats ORDER BY 1, 2`,
			`SELECT projection_key, version, supporting_event_ids::text, reason_codes::text FROM community_projection_inputs ORDER BY 1`,
		} {
			rows, err := pool.Query(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				vals, err := rows.Values()
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&out, "%v|", vals)
			}
			rows.Close()
			out.WriteString(";")
		}
		return out.String()
	}
	before := snapshot()
	if before == ";;" {
		t.Fatal("frozen world is empty")
	}

	// Full helpfulness lifecycle: cast, change, second voter, remove.
	ports := helpfulPorts(hs)
	a := helpfulCaller("voter-iso-a")
	b := helpfulCaller("voter-iso-b")
	cast := func(caller application.Caller, choice domain.Choice, sub string) {
		t.Helper()
		_, err := application.Cast(ctx, ports, caller, application.CastDTO{
			ObservationID: obs.ID, DecisionSequence: 2,
			Choice: choice, ClientSubmissionID: sub,
		})
		if err != nil {
			t.Fatalf("cast %s: %v", sub, err)
		}
	}
	cast(a, domain.ChoiceHelpful, "iso-1")
	cast(a, domain.ChoiceNotHelpful, "iso-2")
	cast(b, domain.ChoiceHelpful, "iso-3")
	if err := application.Remove(ctx, ports, a, obs.ID, 2); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := hs.RebuildTally(ctx, obs.ID, 2); err != nil {
		t.Fatalf("rebuild: %v", err)
	}

	if after := snapshot(); after != before {
		t.Fatalf("helpfulness moved projections/ratings/anchors:\nbefore %s\nafter  %s", before, after)
	}
}
