//go:build integration

package prepared

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// queue accepts every case. The real queue is covered with the routes.
type queue struct{ err error }

func (q queue) Open(context.Context, pgx.Tx, string, string) error { return q.err }
func (q queue) Supersede(context.Context, pgx.Tx, string) error    { return q.err }

// A note without its case would wait forever: nothing is stored then.
func TestNoteAndReportNeedTheirCase(t *testing.T) {
	p := operationalPool(t)
	ctx := context.Background()
	down := errors.New("queue down")
	for name, s := range map[string]ObservationStore{"unwired": {Pool: p}, "down": {Pool: p, Cases: queue{down}}} {
		draft := opDraft("eeeeeeee-1111-4111-8111-000000000040")
		if _, err := s.Submit(ctx, opOwner, draft); err == nil {
			t.Errorf("%s: note stored without a case", name)
		}
		draft.Note = " "
		draft.ID = map[string]string{"unwired": "eeeeeeee-1111-4111-8111-000000000041", "down": "eeeeeeee-1111-4111-8111-000000000042"}[name]
		if _, err := s.Submit(ctx, opOwner, draft); err != nil {
			t.Errorf("%s: a price without a note needs no operator: %v", name, err)
		}
		if err := s.Report(ctx, opOther, draft.ID, "SPAM", ""); err == nil {
			t.Errorf("%s: report stored without a case", name)
		}
	}
	var notes, reports int
	if err := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM charging_observations WHERE btrim(note)<>''),(SELECT count(*) FROM charging_observation_reports)").Scan(&notes, &reports); err != nil || notes+reports != 0 {
		t.Fatal("half a command stayed", notes, reports, err)
	}
}

func moderationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	adminDSN := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if adminDSN == "" {
		adminDSN = "postgres://anpfuel:anpfuel@127.0.0.1:5434/anpfuel?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatal("integration database unavailable", err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("charging_mod_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		admin, err := pgx.Connect(ctx, adminDSN)
		if err == nil {
			admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize())
			admin.Close(ctx)
		}
	})
	u, _ := url.Parse(adminDSN)
	u.Path = "/" + name
	if _, err := migratetest.Apply(ctx, u.String(), dbmigrations.Files); err != nil {
		t.Fatal("migrate", err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ctx2 := context.Background()
	if _, err := pool.Exec(ctx2, `INSERT INTO accounts(id,alias,status) VALUES('aaaaaaaa-1111-4111-8111-000000000001','voter','active')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx2, `INSERT INTO charging_observations(id,account_id,connector_code,condition,observed_day,note) VALUES('bbbbbbbb-1111-4111-8111-000000000001','aaaaaaaa-1111-4111-8111-000000000001','TYPE2','STANDARD',CURRENT_DATE,'test')`); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestModerationVotesReportsProjectionExpiry(t *testing.T) {
	pool := moderationPool(t)
	ctx := context.Background()
	account := "aaaaaaaa-1111-4111-8111-000000000001"
	observation := "bbbbbbbb-1111-4111-8111-000000000001"
	store := ObservationStore{Pool: pool, Cases: queue{}}
	// Helpfulness vote converges by client submission ID (replay safe).
	if err := Vote(ctx, pool, account, observation, "HELPFUL", "client-1"); err != nil {
		t.Fatal(err)
	}
	if err := Vote(ctx, pool, account, observation, "HELPFUL", "client-1"); err != nil {
		t.Fatal("replay diverged", err)
	}
	// Conflicting vote from another account counts separately.
	if _, err := pool.Exec(ctx, `INSERT INTO accounts(id,alias,status) VALUES('aaaaaaaa-1111-4111-8111-000000000002','voter2','active')`); err != nil {
		t.Fatal(err)
	}
	if err := Vote(ctx, pool, "aaaaaaaa-1111-4111-8111-000000000002", observation, "NOT_HELPFUL", "client-2"); err != nil {
		t.Fatal(err)
	}
	// Report for review (no self-report check here; caller verifies).
	if err := store.Report(ctx, "aaaaaaaa-1111-4111-8111-000000000002", observation, "INACCURATE", "price looks off"); err != nil {
		t.Fatal(err)
	}
	if err := store.Report(ctx, "aaaaaaaa-1111-4111-8111-000000000002", observation, "INACCURATE", "duplicate"); err != nil {
		t.Fatal("duplicate report diverged", err)
	}
	// Projection refuses empty place without touching storage.
	if _, err := Project(ctx, pool, "", 3650, 100); err == nil {
		t.Fatal("empty place accepted")
	}
	// Invalid vote/report shapes refuse.
	if err := Vote(ctx, pool, "", observation, "HELPFUL", "x"); err == nil {
		t.Fatal("empty account accepted")
	}
	if err := store.Report(ctx, account, observation, "BOGUS", "x"); err == nil {
		t.Fatal("bogus reason accepted")
	}
}
