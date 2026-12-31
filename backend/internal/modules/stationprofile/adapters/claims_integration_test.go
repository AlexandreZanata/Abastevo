//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	stationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func freshClaimDB(t *testing.T) (*pgxpool.Pool, ClaimStore, string) {
	t.Helper()
	adminDSN := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if adminDSN == "" {
		adminDSN = "postgres://anpfuel:anpfuel@127.0.0.1:5434/anpfuel?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("claim_test_%d", time.Now().UnixNano())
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
	parsed, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	parsed.Path = "/" + name
	dsn := parsed.String()
	if _, err := migratetest.Apply(ctx, dsn, dbmigrations.Files); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	var stationID string
	if err := pool.QueryRow(ctx, "INSERT INTO directory_stations (id, display_name) VALUES (gen_random_uuid(), 'Posto Claim') RETURNING id::text").Scan(&stationID); err != nil {
		t.Fatalf("seed station: %v", err)
	}
	return pool, ClaimStore{Q: stationprofile.New(pool)}, stationID
}

// anotherStation adds a station, because one account has only one open claim
// for each (BR-CLAIM-007).
func anotherStation(t *testing.T, pool *pgxpool.Pool) (id string) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), "INSERT INTO directory_stations (id, display_name) VALUES (gen_random_uuid(), 'Posto Claim') RETURNING id::text").Scan(&id); err != nil {
		t.Fatalf("seed station: %v", err)
	}
	return id
}

func claimLifecyclePorts(pool *pgxpool.Pool, store ClaimStore) application.ClaimPorts {
	n := 0
	var idMu sync.Mutex
	return application.ClaimPorts{
		Store: store,
		Tx:    Transactions{Pool: pool},
		Clock: func() time.Time { return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			idMu.Lock()
			defer idMu.Unlock()
			n++
			return fmt.Sprintf("00000000-0000-4000-8000-%012d", n), nil
		},
		OperatorOf: func(context.Context, string) (string, string, bool, error) {
			return "04218406000104", "registry", true, nil
		},
	}
}

func TestClaimIntegrationLifecycleAndPrivacy(t *testing.T) {
	pool, store, stationID := freshClaimDB(t)
	ctx := context.Background()
	ports := claimLifecyclePorts(pool, store)

	first, created, err := application.OpenClaim(ctx, ports, "11111111-1111-4111-8111-111111111111", stationID, "administrator", []string{"profile.edit"}, "key-1")
	if err != nil || !created {
		t.Fatalf("open = %+v, %v, %v", first, created, err)
	}
	// Competing claim from another account stays a separate private
	// row (no leakage, no shared visibility).
	second, created, err := application.OpenClaim(ctx, ports, "22222222-2222-4222-8222-222222222222", stationID, "manager", []string{"profile.edit"}, "key-1")
	if err != nil || !created || second.ID == first.ID {
		t.Fatalf("competing = %+v, %v, %v", second, created, err)
	}
	if _, err := application.ClaimStatus(ctx, store, "22222222-2222-4222-8222-222222222222", first.ID); err == nil {
		t.Fatal("cross-account status must fail")
	}
	// Reissue versions the challenge and kills the prior binding.
	reissued, err := application.ReissueDeclaration(ctx, ports, "11111111-1111-4111-8111-111111111111", first.ID)
	if err != nil || reissued.Version != 2 || reissued.Declaration == first.Declaration {
		t.Fatalf("reissue = %+v, err = %v", reissued, err)
	}
	// Parallel identical opens converge on one claim. A loser can land
	// in the winner's publish window and get the documented retryable
	// transient; like a real client it replays the same request until
	// the declaration is visible, then convergence must be exact.
	raced := anotherStation(t, pool)
	var wg sync.WaitGroup
	type result struct {
		id      string
		created bool
		err     error
	}
	results := make([]result, 4)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var claim application.Claim
			var created bool
			var err error
			for attempt := 0; attempt < 50; attempt++ {
				claim, created, err = application.OpenClaim(ctx, ports, "11111111-1111-4111-8111-111111111111", raced, "administrator", []string{"profile.edit"}, "key-race")
				if !errors.Is(err, application.ErrClaimBusy) {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			results[i] = result{id: claim.ID, created: created, err: err}
		}(i)
	}
	wg.Wait()
	ids := map[string]bool{}
	createdCount := 0
	for i, res := range results {
		if res.err != nil {
			t.Fatalf("race %d: %v", i, res.err)
		}
		ids[res.id] = true
		if res.created {
			createdCount++
		}
	}
	if len(ids) != 1 || createdCount != 1 {
		t.Fatalf("race diverged: %+v", results)
	}
	// Cancel closes; status stays owner-readable as cancelled.
	if err := application.CancelClaim(ctx, store, "11111111-1111-4111-8111-111111111111", first.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	closed, err := application.ClaimStatus(ctx, store, "11111111-1111-4111-8111-111111111111", first.ID)
	if err != nil || closed.State != "cancelled" {
		t.Fatalf("closed = %+v, err = %v", closed, err)
	}
}

func TestOwnerStatusAfterDeclarationConsumedIntegration(t *testing.T) {
	pool, store, stationID := freshClaimDB(t)
	ctx := context.Background()
	accountID := "11111111-1111-4111-8111-111111111111"
	claim, _, err := application.OpenClaim(ctx, claimLifecyclePorts(pool, store), accountID, stationID, "manager", []string{"profile.edit"}, "status-consumed-live")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE claim_declarations SET state='consumed' WHERE claim_id=$1::uuid", claim.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE profile_claims SET state='approved' WHERE id=$1::uuid", claim.ID); err != nil {
		t.Fatal(err)
	}
	status, err := application.ClaimStatus(ctx, store, accountID, claim.ID)
	if err != nil || status.DeclarationState != "consumed" || status.State != "approved" {
		t.Fatalf("terminal owner status lost: %v", err)
	}
	if _, err := store.ActiveDeclaration(ctx, claim.ID); err == nil {
		t.Fatal("consumed proof regained active declaration")
	}
	if _, err := application.ClaimStatus(ctx, store, "foreign", claim.ID); err == nil {
		t.Fatal("foreign status leaked")
	}
}

// However many calls run at once, one declaration of a claim is active, and a
// claim that was left without one can go on.
func TestReissueKeepsOneActiveDeclaration(t *testing.T) {
	pool, store, stationID := freshClaimDB(t)
	ctx := context.Background()
	accountID := "11111111-1111-4111-8111-111111111111"
	ports := claimLifecyclePorts(pool, store)
	claim, _, err := application.OpenClaim(ctx, ports, accountID, stationID, "manager", []string{"profile.edit"}, "reissue")
	if err != nil {
		t.Fatal(err)
	}
	states := func() (active, versions, highest int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state = 'active'), count(DISTINCT version), max(version) FROM claim_declarations WHERE claim_id = $1::uuid`, claim.ID).Scan(&active, &versions, &highest); err != nil {
			t.Fatal(err)
		}
		return active, versions, highest
	}
	const rounds, callers = 5, 6
	for round := range rounds {
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range callers {
			wg.Go(func() {
				<-start
				if _, err := application.ReissueDeclaration(ctx, ports, accountID, claim.ID); err != nil {
					t.Errorf("round %d: %v", round, err)
				}
			})
		}
		close(start)
		wg.Wait()
		if active, versions, highest := states(); active != 1 || versions != highest || highest != 1+callers*(round+1) {
			t.Fatalf("round %d: %d active declarations, %d versions up to %d", round, active, versions, highest)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE claim_declarations SET state = 'superseded' WHERE claim_id = $1::uuid`, claim.ID); err != nil {
		t.Fatal(err)
	}
	fresh, err := application.ReissueDeclaration(ctx, ports, accountID, claim.ID)
	if active, _, highest := states(); err != nil || active != 1 || fresh.Version != highest {
		t.Fatalf("a claim without an active declaration: %v, %d active, version %d of %d", err, active, fresh.Version, highest)
	}
}

// together runs work n times at the same moment and counts the answers that
// were refused for the limit; any other failure ends the test.
func together(t *testing.T, n int, limit error, work func(i int) error) (refused int) {
	t.Helper()
	start, answers := make(chan struct{}), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { <-start; answers[i] = work(i) })
	}
	close(start)
	wg.Wait()
	for _, err := range answers {
		switch {
		case errors.Is(err, limit):
			refused++
		case err != nil:
			t.Errorf("unexpected answer: %v", err)
		}
	}
	return refused
}

func TestOpenClaimsStayWithinTheLimit(t *testing.T) {
	pool, store, stationID := freshClaimDB(t)
	ctx := context.Background()
	ports := claimLifecyclePorts(pool, store)
	ports.NewID = newReviewID
	const limit, callers = 3, 8
	stations := []string{stationID}
	for len(stations) < limit-1+callers {
		stations = append(stations, anotherStation(t, pool))
	}
	for round := range 5 {
		account := fmt.Sprintf("11111111-1111-4111-8111-%012d", round)
		open := func(station int, key string) (application.Claim, bool, error) {
			return application.OpenClaim(ctx, ports, account, stations[station], "manager", []string{"profile.edit"}, key)
		}
		for i := range limit - 1 {
			if _, _, err := open(i, fmt.Sprint("stored ", i)); err != nil {
				t.Fatal(err)
			}
		}
		refused := together(t, callers, application.ErrClaimQuota, func(i int) error { _, _, err := open(limit-1+i, fmt.Sprint("together ", i)); return err })
		if stored, err := store.CountOpenClaims(ctx, account); err != nil || stored != limit || refused != callers-1 {
			t.Fatalf("round %d: %d open, %d refused, %v", round, stored, refused, err)
		}
		// The answer of an open claim is repeated at the limit too.
		if again, created, err := open(0, "stored 0"); err != nil || created || again.Declaration == "" {
			t.Fatalf("replay at the limit: %+v, %v, %v", again, created, err)
		}
	}
}

// BR-CLAIM-007: however many calls run at once, one account has one open claim
// for a station. Another account keeps its own, and a closed one frees the place.
func TestOneOpenClaimForEachAccountAndStation(t *testing.T) {
	pool, store, _ := freshClaimDB(t)
	ctx := context.Background()
	ports := claimLifecyclePorts(pool, store)
	ports.NewID = newReviewID
	const callers = 8
	mine, other := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	for round := range 3 {
		station := anotherStation(t, pool)
		open := func(account, key string) (application.Claim, bool, error) {
			return application.OpenClaim(ctx, ports, account, station, "manager", []string{"profile.edit"}, fmt.Sprint(round, key))
		}
		refused := together(t, callers, application.ErrClaimDuplicate, func(i int) error { _, _, err := open(mine, fmt.Sprint(" together ", i)); return err })
		var id string
		var stored int
		if err := pool.QueryRow(ctx, `SELECT min(id::text), count(*) FROM profile_claims WHERE account_id = $1 AND station_id = $2`, mine, station).Scan(&id, &stored); err != nil || stored != 1 || refused != callers-1 {
			t.Fatalf("round %d: %d stored, %d refused, %v", round, stored, refused, err)
		}
		if _, created, err := open(other, " competing"); err != nil || !created {
			t.Fatalf("round %d, another account: %v, %v", round, created, err)
		}
		if err := application.CancelClaim(ctx, store, mine, id); err != nil {
			t.Fatal(err)
		}
		if _, created, err := open(mine, " again"); err != nil || !created {
			t.Fatalf("round %d, after the cancellation: %v, %v", round, created, err)
		}
		if _, err := pool.Exec(ctx, `UPDATE profile_claims SET state = 'denied' WHERE station_id = $1`, station); err != nil {
			t.Fatal(err)
		}
	}
}
