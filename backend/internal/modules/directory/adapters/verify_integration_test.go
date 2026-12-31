//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const verifyCSV = `CNPJ;RAZAO_SOCIAL;COD_IBGE;UF;SITUACAO;ATO_AUTORIZACAO
04218406000104;[P27-TEST] ALFA;3550308;SP;ATIVA;PRC-1
`

func verifyTestSetup(t *testing.T) (*pgxpool.Pool, *IntakeStore, RegistryCanonicalizer, application.IntakeService) {
	t.Helper()
	pool, _, canon := freshRegistryDB(t)
	ctx := context.Background()
	registryStore := &registry.PGStore{Q: directory.New(pool)}
	if _, err := registry.StageCSV(ctx, registryStore, "verify-src", strings.NewReader(verifyCSV), registry.Limits{MaxBytes: 1 << 20, MaxRows: 100, BatchSize: 10}); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if _, err := registry.ReconcileRun(ctx, registryStore, canon, registry.SourceCSV, "verify-src"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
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
	return pool, store, canon, svc
}

func verifyHandler(store *IntakeStore, canon RegistryCanonicalizer) jobs.VerifySweep {
	n := 100
	return jobs.VerifySweep{
		Store:    store,
		Official: canon.Repo.OfficialStation,
		Resolve:  canon.Repo.ResolveOfficial,
		NewID: func() (string, error) {
			n++
			return fmt.Sprintf("00000000-0000-4000-8000-%012d", n), nil
		},
		Batch: 25,
	}
}

func suggestionInput(cnpj, ibge string, lat, lon float64, hasCoords bool) application.ProposalInput {
	return application.ProposalInput{
		DisplayName: "Posto Alfa", MunicipalityCode: ibge, State: "SP",
		CNPJ: cnpj, Latitude: lat, Longitude: lon, HasCoords: hasCoords,
	}
}

func TestVerifyIntegrationApprovesExactMatchWithPin(t *testing.T) {
	pool, store, canon, svc := verifyTestSetup(t)
	ctx := context.Background()
	acc := "11111111-1111-4111-8111-111111111111"

	created, _, err := svc.Submit(ctx, acc, "key-exact", suggestionInput("04218406000104", "3550308", -23.55, -46.63, true))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	handler := verifyHandler(store, canon)
	payload, _ := json.Marshal(map[string]any{"version": 1, "batch": 25})
	if err := handler.Handle(ctx, platformjobs.Job{Kind: handler.Kind(), Payload: payload}); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	owned, err := svc.Owned(ctx, acc, created.ID)
	if err != nil || owned.State != "approved" {
		t.Fatalf("owned = %+v, err = %v", owned, err)
	}
	// The user pin recorded as an unknown-quality revision: preserved
	// for review, never projected as canonical geometry.
	var qualities []string
	rows, err := pool.Query(ctx, "SELECT quality FROM directory_location_revisions WHERE provider = 'suggestion'")
	if err != nil {
		t.Fatalf("revisions: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var quality string
		if err := rows.Scan(&quality); err != nil {
			t.Fatalf("scan: %v", err)
		}
		qualities = append(qualities, quality)
	}
	if len(qualities) != 1 || qualities[0] != "unknown" {
		t.Fatalf("pin qualities = %v", qualities)
	}
	var projected *string
	if err := pool.QueryRow(ctx, "SELECT current_quality FROM directory_stations WHERE id = (SELECT station_id FROM directory_identifiers WHERE kind = 'CNPJ' AND normalized_value = '04218406000104' AND valid_to IS NULL)").Scan(&projected); err != nil {
		t.Fatalf("projection: %v", err)
	}
	if projected != nil {
		t.Fatalf("user pin must not project: %v", *projected)
	}
}

func TestVerifyIntegrationConflictStaysPending(t *testing.T) {
	_, store, canon, svc := verifyTestSetup(t)
	ctx := context.Background()
	acc := "11111111-1111-4111-8111-111111111111"

	// Same CNPJ as the official assertion but a conflicting
	// municipality: automation must defer to human review, never
	// auto-approve and never auto-reject.
	created, _, err := svc.Submit(ctx, acc, "key-conflict", suggestionInput("04218406000104", "3106200", 0, 0, false))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	handler := verifyHandler(store, canon)
	payload, _ := json.Marshal(map[string]any{"version": 1, "batch": 25})
	if err := handler.Handle(ctx, platformjobs.Job{Kind: handler.Kind(), Payload: payload}); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	owned, err := svc.Owned(ctx, acc, created.ID)
	if err != nil || owned.State != application.SuggestionPending {
		t.Fatalf("owned = %+v, err = %v (must stay pending)", owned, err)
	}
}

func TestDecideIntegrationConcurrentReviewers(t *testing.T) {
	pool, store, _, svc := verifyTestSetup(t)
	ctx := context.Background()
	acc := "11111111-1111-4111-8111-111111111111"

	created, _, err := svc.Submit(ctx, acc, "key-race", suggestionInput("04218406000104", "3550308", 0, 0, false))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	ports := application.VerifyPorts{
		Store: store,
		NewID: func() (string, error) {
			return fmt.Sprintf("00000000-0000-4000-8000-%012d", time.Now().UnixNano()%1000000000000), nil
		},
	}
	// Both reviewers see a pending suggestion before either decides.
	var seen sync.WaitGroup
	seen.Add(2)
	ports.AccountLive = func(context.Context, string) (bool, error) {
		seen.Done()
		seen.Wait()
		return true, nil
	}
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = application.Decide(ctx, ports, created.ID, "op-1", true, "looks right", "")
		}(i)
	}
	wg.Wait()
	wins := 0
	for _, err := range results {
		if err == nil {
			wins++
		} else if err != application.ErrVerifyClosed {
			t.Fatalf("unexpected err: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("wins = %d, want exactly 1", wins)
	}
	var decisions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM suggestion_decisions`).Scan(&decisions); err != nil || decisions != 1 {
		t.Fatalf("%d decisions recorded, want the one that counts: %v", decisions, err)
	}
}

// A company that the registry lists and that has no station yet. A suggestion
// for another city creates nothing; one for the same city creates the station
// with the name of the registry.
func TestVerifyIntegrationConflictCreatesNoStation(t *testing.T) {
	pool, store, canon, svc := verifyTestSetup(t)
	ctx := context.Background()
	if _, err := registry.StageCSV(ctx, &registry.PGStore{Q: directory.New(pool)}, "not-published", strings.NewReader(`CNPJ;RAZAO_SOCIAL;COD_IBGE;UF;SITUACAO;ATO_AUTORIZACAO
12ABC34501DE35;[P27-TEST] GAMA;3550308;SP;ATIVA;PRC-2
`), registry.Limits{MaxBytes: 1 << 20, MaxRows: 100, BatchSize: 10}); err != nil {
		t.Fatal(err)
	}
	stations := func() (count int, name string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*), coalesce(max(s.display_name) FILTER (WHERE i.normalized_value = '12ABC34501DE35'), '') FROM directory_stations s LEFT JOIN directory_identifiers i ON i.station_id = s.id`).Scan(&count, &name); err != nil {
			t.Fatal(err)
		}
		return count, name
	}
	before, _ := stations()
	handler := verifyHandler(store, canon)
	payload, _ := json.Marshal(map[string]any{"version": 1, "batch": 25})
	for _, step := range []struct {
		city, state, name string
		created           int
	}{{"3106200", "MG", "", 0}, {"3550308", "MG", "", 0}, {"3550308", "SP", "[P27-TEST] GAMA", 1}} {
		input := suggestionInput("12ABC34501DE35", step.city, 0, 0, false)
		input.State, input.DisplayName = step.state, "Nome digitado"
		if _, _, err := svc.Submit(ctx, "11111111-1111-4111-8111-111111111111", step.city+step.state, input); err != nil {
			t.Fatal(err)
		}
		if err := handler.Handle(ctx, platformjobs.Job{Kind: handler.Kind(), Payload: payload}); err != nil {
			t.Fatal(err)
		}
		if count, name := stations(); count != before+step.created || name != step.name {
			t.Fatalf("%s/%s: %d stations, was %d, named %q", step.city, step.state, count, before, name)
		}
	}
}

func TestVerifyIntegrationSuspendedAuthorStaysPending(t *testing.T) {
	pool, store, canon, svc := verifyTestSetup(t)
	ctx := context.Background()
	suspendedAcc := "33333333-3333-4333-8333-333333333333"
	if _, err := pool.Exec(ctx,
		"INSERT INTO accounts (id, alias, status) VALUES ($1, 'suspended-author', 'suspended')",
		suspendedAcc); err != nil {
		t.Fatalf("seed account: %v", err)
	}

	created, _, err := svc.Submit(ctx, suspendedAcc, "key-susp", suggestionInput("04218406000104", "3550308", 0, 0, false))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	handler := verifyHandler(store, canon)
	handler.AccountLive = func(ctx context.Context, accountID string) (bool, error) {
		var status string
		if err := pool.QueryRow(ctx, "SELECT status FROM accounts WHERE id = $1", accountID).Scan(&status); err != nil {
			return false, err
		}
		return status == "active", nil
	}
	payload, _ := json.Marshal(map[string]any{"version": 1, "batch": 25})
	if err := handler.Handle(ctx, platformjobs.Job{Kind: handler.Kind(), Payload: payload}); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	owned, err := svc.Owned(ctx, suspendedAcc, created.ID)
	if err != nil || owned.State != application.SuggestionPending {
		t.Fatalf("owned = %+v, err = %v (suspended author must stay pending)", owned, err)
	}
}

// A decision that cannot be written whole leaves the suggestion pending, and a
// repeated one adds nothing.
func TestDecisionIsWrittenWholeOrNotAtAll(t *testing.T) {
	pool, store, canon, svc := verifyTestSetup(t)
	ctx := context.Background()
	const acc = "11111111-1111-4111-8111-111111111111"
	created, _, err := svc.Submit(ctx, acc, "key-whole", suggestionInput("04218406000104", "3550308", -23.55, -46.63, true))
	if err != nil {
		t.Fatal(err)
	}
	station, err := canon.Repo.ResolveCNPJ(ctx, "04218406000104", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	decide := func(stationID string) (int64, error) {
		id, _ := NewUUIDv4()
		return store.DecideSuggestion(ctx, application.SuggestionDecision{ID: id, SuggestionID: created.ID, Decision: application.DecisionApproved, Reason: "same place", Reviewer: "op-1", StationID: stationID, Pin: &application.Pin{Latitude: -23.55, Longitude: -46.63}})
	}
	check := func(step, state string, written int) {
		t.Helper()
		var decisions, pins int
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM suggestion_decisions), (SELECT count(*) FROM directory_location_revisions WHERE source_reference = 'suggestion:' || $1)`, created.ID).Scan(&decisions, &pins); err != nil {
			t.Fatal(err)
		}
		if owned, err := svc.Owned(ctx, acc, created.ID); err != nil || owned.State != state || decisions != written || pins != written {
			t.Fatalf("%s: %+v, %v, %d decisions, %d points", step, owned, err, decisions, pins)
		}
	}
	if _, err := decide("99999999-9999-4999-8999-999999999999"); err == nil {
		t.Fatal("an unknown station was approved")
	}
	check("unknown station", application.SuggestionPending, 0)
	if n, err := decide(station.ID); err != nil || n != 1 {
		t.Fatalf("decide = %d, %v", n, err)
	}
	check("decided", "approved", 1)
	if n, err := decide(station.ID); err != nil || n != 0 {
		t.Fatalf("again = %d, %v", n, err)
	}
	check("again", "approved", 1)
}

// A full batch of old suggestions that nothing can resolve does not hold the
// newer ones: each pass takes the ones that waited longest since their last look.
func TestOldSuggestionsDoNotHoldTheNewOnes(t *testing.T) {
	pool, store, canon, svc := verifyTestSetup(t)
	ctx := t.Context()
	acc := "11111111-1111-4111-8111-111111111111"
	if _, err := pool.Exec(ctx, `INSERT INTO station_suggestions (id, account_id, client_submission_id, proposal, created_at)
		SELECT gen_random_uuid(), $1, 'old-' || n, jsonb_build_object('DisplayName', 'Posto ' || n, 'CNPJ', lpad(n::text, 14, '9'), 'MunicipalityCode', '3550308', 'State', 'SP'),
			now() - interval '90 days' + n * interval '1 minute'
		FROM generate_series(1, 60) n`, acc); err != nil {
		t.Fatal(err)
	}
	created, _, err := svc.Submit(ctx, acc, "key-new", suggestionInput("04218406000104", "3550308", 0, 0, false))
	if err != nil {
		t.Fatal(err)
	}
	handler := verifyHandler(store, canon)
	payload := []byte(`{"version":1,"batch":25}`)
	state := func() string {
		t.Helper()
		owned, err := svc.Owned(ctx, acc, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		return owned.State
	}
	for range 3 {
		if err := handler.Handle(ctx, platformjobs.Job{Kind: handler.Kind(), Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	if got := state(); got != application.DecisionApproved {
		t.Fatalf("after three passes of 25 over 61 suggestions the new one is %q", got)
	}
}

// One suggestion that ends in an error does not stop the rest of the pass, and
// the job still says that it failed.
func TestOneFaultySuggestionDoesNotStopThePass(t *testing.T) {
	pool, store, canon, svc := verifyTestSetup(t)
	ctx := t.Context()
	acc := "11111111-1111-4111-8111-111111111111"
	if _, err := pool.Exec(ctx, `INSERT INTO station_suggestions (id, account_id, client_submission_id, proposal, created_at)
		VALUES (gen_random_uuid(), $1, 'old', '{"CNPJ":"99999999999999","MunicipalityCode":"3550308","State":"SP"}', now() - interval '1 day')`, acc); err != nil {
		t.Fatal(err)
	}
	created, _, err := svc.Submit(ctx, acc, "key-new", suggestionInput("04218406000104", "3550308", 0, 0, false))
	if err != nil {
		t.Fatal(err)
	}
	fault := errors.New("synthetic registry fault")
	handler := verifyHandler(store, canon)
	official := handler.Official
	handler.Official = func(ctx context.Context, cnpj string) (application.OfficialStation, error) {
		if cnpj == "99999999999999" {
			return application.OfficialStation{}, fault
		}
		return official(ctx, cnpj)
	}
	if err := handler.Handle(ctx, platformjobs.Job{Kind: handler.Kind(), Payload: []byte(`{"version":1,"batch":25}`)}); !errors.Is(err, fault) {
		t.Fatalf("err = %v, want the fault", err)
	}
	if owned, err := svc.Owned(ctx, acc, created.ID); err != nil || owned.State != application.DecisionApproved {
		t.Fatalf("the suggestion behind the fault is %q, err %v", owned.State, err)
	}
}
