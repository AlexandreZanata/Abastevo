//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func intakeTestDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://anpfuel:anpfuel@127.0.0.1:5434/anpfuel?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("integration database unreachable: %v", err)
	}
	defer conn.Close(ctx)
	return dsn
}

func freshIntake(t *testing.T) (application.IntakeService, *IntakeStore) {
	t.Helper()
	adminDSN := intakeTestDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("intake_test_%d", time.Now().UnixNano())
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
	store := &IntakeStore{Q: directory.New(pool), Pool: pool}
	n := 0
	svc := application.IntakeService{
		Store: store,
		Clock: func() time.Time { return time.Now() },
		NewID: func() (string, error) {
			n++
			return fmt.Sprintf("00000000-0000-4000-8000-%012d", n), nil
		},
	}
	return svc, store
}

func intakeInput() application.ProposalInput {
	return application.ProposalInput{DisplayName: "Posto Novo", MunicipalityCode: "3550308", State: "SP", CNPJ: "04218406000104"}
}

func TestIntakeIntegrationIdempotencyQuotaAndIsolation(t *testing.T) {
	svc, _ := freshIntake(t)
	ctx := context.Background()
	accA, accB := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"

	first, created, err := svc.Submit(ctx, accA, "key-1", intakeInput())
	if err != nil || !created {
		t.Fatalf("submit = %+v, %v, %v", first, created, err)
	}
	// Same key + same body replays the same record (no duplicate row).
	second, created, err := svc.Submit(ctx, accA, "key-1", intakeInput())
	if err != nil || created || second.ID != first.ID {
		t.Fatalf("replay = %+v, %v, %v", second, created, err)
	}
	// Parallel same-station proposals from two accounts stay two
	// private rows (convergence happens at review, never by sharing).
	other, created, err := svc.Submit(ctx, accB, "key-1", intakeInput())
	if err != nil || !created || other.ID == first.ID {
		t.Fatalf("parallel = %+v, %v, %v", other, created, err)
	}
	// Owner isolation at SQL level: foreign reads/cancels fail.
	if _, err := svc.Owned(ctx, accB, first.ID); err == nil {
		t.Fatal("foreign read must fail")
	}
	if err := svc.Cancel(ctx, accB, first.ID); err == nil {
		t.Fatal("foreign cancel must fail")
	}
	// Cancel closes; the record stays readable as cancelled.
	if err := svc.Cancel(ctx, accA, first.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	owned, err := svc.Owned(ctx, accA, first.ID)
	if err != nil || owned.State != application.SuggestionCancelled {
		t.Fatalf("owned = %+v, err = %v", owned, err)
	}
	// Proposal bytes round-trip with the validated CNPJ preserved.
	raw, err := json.Marshal(first.Proposal)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), "04218406000104") {
		t.Fatalf("proposal lost CNPJ: %s", raw)
	}
}

func TestIntakeIntegrationQuotaBoundary(t *testing.T) {
	svc, _ := freshIntake(t)
	ctx := context.Background()
	acc := "44444444-4444-4444-8444-444444444444"

	for i := 0; i < application.MaxSuggestionsPerDay; i++ {
		if _, _, err := svc.Submit(ctx, acc, "quota-key-"+string(rune('a'+i/26))+string(rune('a'+i%26)), intakeInput()); err != nil {
			t.Fatalf("submit %d: %v", i, err)
		}
	}
	if _, _, err := svc.Submit(ctx, acc, "quota-key-over", intakeInput()); err != application.ErrSuggestionQuota {
		t.Fatalf("21st submit err = %v, want quota", err)
	}
}

func TestIntakeIntegrationChargingIsPrivateAndOutsideFuelQueue(t *testing.T) {
	svc, store := freshIntake(t)
	ctx := context.Background()
	owner := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	input := application.ProposalInput{
		Kind: application.ProposalChargingSite, PublicAddress: "Synthetic Street, 7",
		MunicipalityCode: "3550308", State: "SP",
	}
	created, fresh, err := svc.Submit(ctx, owner, "charge-1", input)
	if err != nil || !fresh || created.State != application.SuggestionPending ||
		created.Proposal.Kind != input.Kind || created.Proposal.DisplayName != "" ||
		created.Proposal.PublicAddress != input.PublicAddress {
		t.Fatalf("typed intake = %+v, %v, %v", created, fresh, err)
	}
	replayed, fresh, err := svc.Submit(ctx, owner, "charge-1", input)
	if err != nil || fresh || replayed.ID != created.ID {
		t.Fatalf("typed replay = %+v, %v, %v", replayed, fresh, err)
	}
	if _, err := svc.Owned(ctx, other, created.ID); err != application.ErrSuggestionNotFound {
		t.Fatalf("foreign private read = %v", err)
	}
	if rows, err := store.TakePending(ctx, 25); err != nil || len(rows) != 0 {
		t.Fatalf("fuel pending queue received charger: %v, %v", rows, err)
	}
	if _, _, err := svc.Submit(ctx, owner, "fuel-1", intakeInput()); err != nil {
		t.Fatal(err)
	}
	if rows, err := store.TakePending(ctx, 25); err != nil || len(rows) != 1 {
		t.Fatalf("fuel pending queue lost fuel proposal: %v, %v", rows, err)
	}
}

// together runs work n times at the same moment and returns what each answered.
func together(n int, work func(i int) error) []error {
	start, answers := make(chan struct{}), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { <-start; answers[i] = work(i) })
	}
	close(start)
	wg.Wait()
	return answers
}

func countErrors(t *testing.T, answers []error, want error) (n int) {
	t.Helper()
	for _, err := range answers {
		switch {
		case errors.Is(err, want):
			n++
		case err != nil:
			t.Errorf("unexpected answer: %v", err)
		}
	}
	return n
}

func TestIntakeIntegrationQuotaHoldsUnderConcurrency(t *testing.T) {
	svc, _ := freshIntake(t)
	svc.NewID = NewUUIDv4
	ctx := context.Background()
	const callers = 8
	for round := range 5 {
		account, _ := NewUUIDv4()
		for i := range application.MaxSuggestionsPerDay - 1 {
			if _, _, err := svc.Submit(ctx, account, fmt.Sprint("stored ", i), intakeInput()); err != nil {
				t.Fatal(err)
			}
		}
		refused := countErrors(t, together(callers, func(i int) error {
			_, _, err := svc.Submit(ctx, account, fmt.Sprint("together ", i), intakeInput())
			return err
		}), application.ErrSuggestionQuota)
		if stored, _, err := svc.ListOwned(ctx, account, 100, ""); err != nil || len(stored) != application.MaxSuggestionsPerDay || refused != callers-1 {
			t.Fatalf("round %d: %d stored, %d refused, %v", round, len(stored), refused, err)
		}
	}
}

// A lost answer is repeated with the same key: it returns the stored record
// also when no other one would fit today.
func TestIntakeIntegrationReplayAtTheLimit(t *testing.T) {
	svc, _ := freshIntake(t)
	svc.NewID = NewUUIDv4
	ctx := context.Background()
	account, _ := NewUUIDv4()
	var last application.Suggestion
	for i := range application.MaxSuggestionsPerDay {
		var err error
		if last, _, err = svc.Submit(ctx, account, fmt.Sprint("key ", i), intakeInput()); err != nil {
			t.Fatal(err)
		}
	}
	again, created, err := svc.Submit(ctx, account, fmt.Sprint("key ", application.MaxSuggestionsPerDay-1), intakeInput())
	if err != nil || created || again.ID != last.ID {
		t.Fatalf("replay at the limit = %+v, %v, %v", again, created, err)
	}
	changed := intakeInput()
	changed.DisplayName = "Posto Trocado"
	if _, _, err := svc.Submit(ctx, account, "key 0", changed); !errors.Is(err, application.ErrSuggestionConflict) {
		t.Fatalf("another request with a used key: %v", err)
	}
}
