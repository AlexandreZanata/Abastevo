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
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func freshProofDB(t *testing.T) (*pgxpool.Pool, ClaimStore, ProofStore, string) {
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
	name := fmt.Sprintf("proof_test_%d", time.Now().UnixNano())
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
	queries := stationprofile.New(pool)
	var stationID string
	if err := pool.QueryRow(ctx, "INSERT INTO directory_stations (id, display_name) VALUES (gen_random_uuid(), 'Posto Prova') RETURNING id::text").Scan(&stationID); err != nil {
		t.Fatalf("seed station: %v", err)
	}
	return pool, ClaimStore{Q: queries}, ProofStore{Q: queries}, stationID
}

type memoryProofBytes struct {
	mu      sync.Mutex
	objects map[string][]byte
	deleted int
}

func (m *memoryProofBytes) Put(_ context.Context, key string, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.objects == nil {
		m.objects = map[string][]byte{}
	}
	m.objects[key] = body
	return nil
}

func (m *memoryProofBytes) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	m.deleted++
	return nil
}

func validProofPDF() []byte {
	raw := append([]byte("%PDF-1.7\n"), make([]byte, 300)...)
	for i := range raw[9:] {
		raw[9+i] = 'c'
	}
	return raw
}

func TestProofIntegrationLifecycleExpiryAndRace(t *testing.T) {
	pool, claimStore, proofStore, stationID := freshProofDB(t)
	ctx := context.Background()
	n := 0
	ports := application.ClaimPorts{
		Store: claimStore,
		Tx:    Transactions{Pool: pool},
		Clock: func() time.Time { return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			n++
			return fmt.Sprintf("00000000-0000-4000-8000-%012d", n), nil
		},
		OperatorOf: func(context.Context, string) (string, string, bool, error) {
			return "04218406000104", "registry", true, nil
		},
	}
	claim, created, err := application.OpenClaim(ctx, ports, "11111111-1111-4111-8111-111111111111", stationID, "administrator", []string{"profile.edit"}, "proof-int-1")
	if err != nil || !created {
		t.Fatalf("open = %+v, %v, %v", claim, created, err)
	}
	declaration, err := claimStore.ActiveDeclaration(ctx, claim.ID)
	if err != nil {
		t.Fatalf("declaration: %v", err)
	}
	proofPorts := application.ProofPorts{
		Proofs: proofStore,
		Claims: claimStore,
		Tx:     Transactions{Pool: pool},
		Clock:  ports.Clock,
		NewID:  ports.NewID,
		Bytes:  &memoryProofBytes{},
	}
	submitted, created, err := application.SubmitProof(ctx, proofPorts, "11111111-1111-4111-8111-111111111111", claim.ID, declaration.ID, "autorizacao.pdf", "application/pdf", "authorization", validProofPDF())
	if err != nil || !created {
		t.Fatalf("submit = %+v, %v, %v", submitted, created, err)
	}
	// Parallel identical redelivery on a fresh claim binds once: one
	// row wins the unique guard, the rest dedup onto it (single active
	// proof per declaration, bytes effectively stored once).
	traceClaim, traceCreated, err := application.OpenClaim(ctx, ports, "11111111-1111-4111-8111-111111111111", anotherStation(t, pool), "administrator", []string{"profile.edit"}, "proof-race-key")
	if err != nil || !traceCreated {
		t.Fatalf("open race claim: %v %+v", err, traceClaim)
	}
	traceDecl, err := claimStore.ActiveDeclaration(ctx, traceClaim.ID)
	if err != nil {
		t.Fatalf("race declaration: %v", err)
	}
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
			proof, created, err := application.SubmitProof(ctx, proofPorts, "11111111-1111-4111-8111-111111111111", traceClaim.ID, traceDecl.ID, "autorizacao.pdf", "application/pdf", "authorization", validProofPDF())
			results[i] = result{id: proof.ID, created: created, err: err}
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
}

// Two deliveries of one document share its record. When storage fails for the
// first one, the second is confirmed only while the bytes stay, whichever of
// them ends first.
func TestProofIntegrationConfirmsOnlyStoredDocuments(t *testing.T) {
	pool, claims, proofs, _ := freshProofDB(t)
	ctx := context.Background()
	const account = "11111111-1111-4111-8111-111111111111"
	for _, secondEndsFirst := range []bool{true, false} {
		ports := claimLifecyclePorts(pool, claims)
		ports.NewID = newReviewID
		claim, _, err := application.OpenClaim(ctx, ports, account, anotherStation(t, pool), "manager", []string{"profile.edit"}, fmt.Sprint("two deliveries ", secondEndsFirst))
		if err != nil {
			t.Fatal(err)
		}
		bytes := &twoDeliveries{firstStarted: make(chan struct{}), firstMayFail: make(chan struct{})}
		submit := func() (application.Proof, error) {
			proof, _, err := application.SubmitProof(ctx, application.ProofPorts{Proofs: proofs, Claims: claims, Tx: Transactions{Pool: pool}, Clock: ports.Clock, NewID: newReviewID, Bytes: bytes},
				account, claim.ID, claim.DeclarationID, "a.pdf", "application/pdf", "scan", validProofPDF())
			return proof, err
		}
		firstEnded := make(chan error, 1)
		go func() { _, err := submit(); firstEnded <- err }()
		<-bytes.firstStarted
		var first error
		if !secondEndsFirst {
			bytes.afterSecond = func() { close(bytes.firstMayFail); first = <-firstEnded }
		}
		_, second := submit()
		if secondEndsFirst {
			close(bytes.firstMayFail)
			first = <-firstEnded
		}
		if first == nil || (second == nil) != secondEndsFirst || (len(bytes.objects) == 1) != secondEndsFirst {
			t.Fatalf("second ends first %v: first %v, second %v, %d stored", secondEndsFirst, first, second, len(bytes.objects))
		}
		last, err := submit()
		if err != nil {
			t.Fatal(err)
		}
		live, err := proofs.GetProof(ctx, last.ID)
		if _, stored := bytes.objects[live.ObjectKey]; err != nil || live.Status != "received" || !stored || len(bytes.objects) != 1 {
			t.Fatalf("second ends first %v: %+v, %v, stored %v of %d", secondEndsFirst, live, err, stored, len(bytes.objects))
		}
	}
}

// A document whose bytes could not be deleted keeps its record and its
// declaration, unless another document has that declaration.
func TestProofIntegrationRestoresADocumentThatStayed(t *testing.T) {
	pool, claims, proofs, stationID := freshProofDB(t)
	ctx := context.Background()
	claim, _, err := application.OpenClaim(ctx, claimLifecyclePorts(pool, claims), "11111111-1111-4111-8111-111111111111", stationID, "manager", []string{"profile.edit"}, "restore")
	if err != nil {
		t.Fatal(err)
	}
	create := func(sha string) string {
		t.Helper()
		id, _ := newReviewID()
		if _, created, err := proofs.CreateProof(ctx, id, claim.ID, claim.DeclarationID, sha, "application/pdf", "scan", sha, 1, time.Now().Add(time.Hour)); err != nil || !created {
			t.Fatalf("create = %v, %v", created, err)
		}
		return id
	}
	reject := func(id string) {
		t.Helper()
		if n, err := proofs.SetProofStatus(ctx, id, "rejected"); err != nil || n != 1 {
			t.Fatalf("reject = %d, %v", n, err)
		}
	}
	first := create("first")
	reject(first)
	if err := proofs.RestoreProof(ctx, first); err != nil {
		t.Fatal(err)
	}
	if row, _ := proofs.GetProof(ctx, first); row.Status != "received" {
		t.Fatalf("restored as %s", row.Status)
	}
	reject(first)
	create("second")
	if err := proofs.RestoreProof(ctx, first); err == nil {
		t.Fatal("two documents hold one declaration")
	}
	if row, _ := proofs.GetProof(ctx, first); row.Status != "rejected" {
		t.Fatalf("status %s", row.Status)
	}
}

func TestLiveDocumentsStayWithinTheLimit(t *testing.T) {
	pool, claims, proofs, _ := freshProofDB(t)
	ctx := context.Background()
	claimPorts := claimLifecyclePorts(pool, claims)
	claimPorts.NewID = newReviewID
	ports := application.ProofPorts{Proofs: proofs, Claims: claims, Tx: Transactions{Pool: pool}, Clock: claimPorts.Clock, NewID: newReviewID, Bytes: &memoryProofBytes{}}
	for round := range 5 {
		account := fmt.Sprintf("22222222-2222-4222-8222-%012d", round)
		var open []application.Claim
		for i := range 3 {
			claim, _, err := application.OpenClaim(ctx, claimPorts, account, anotherStation(t, pool), "manager", []string{"profile.edit"}, fmt.Sprint("claim ", i))
			if err != nil {
				t.Fatal(err)
			}
			open = append(open, claim)
		}
		// All places but one are taken by documents of earlier declarations.
		for i := range domain.MaxLiveProofs - 1 {
			id, _ := newReviewID()
			if _, err := pool.Exec(ctx, `INSERT INTO claim_declarations (id, claim_id, version, nonce_digest, expected_digest, declaration, state, expires_at)
				VALUES ($1, $2, $3, $1::uuid::text, 'digest', 'text', 'superseded', now())`, id, open[0].ID, 10+i); err != nil {
				t.Fatal(err)
			}
			if _, created, err := proofs.CreateProof(ctx, id, open[0].ID, id, id, "application/pdf", "scan", id, 1, time.Now().Add(time.Hour)); err != nil || !created {
				t.Fatalf("stored document: %v, %v", created, err)
			}
		}
		refused := together(t, len(open), application.ErrProofLimit, func(i int) error {
			_, _, err := application.SubmitProof(ctx, ports, account, open[i].ID, open[i].DeclarationID, "a.pdf", "application/pdf", "scan", validProofPDF())
			return err
		})
		if live, err := proofs.LiveProofs(ctx, account); err != nil || live != domain.MaxLiveProofs || refused != len(open)-1 {
			t.Fatalf("round %d: %d documents, %d refused, %v", round, live, refused, err)
		}
	}
}

// twoDeliveries holds the first Put until the test lets it fail.
type twoDeliveries struct {
	memoryProofBytes
	calls                      int
	firstStarted, firstMayFail chan struct{}
	afterSecond                func()
}

func (d *twoDeliveries) Put(ctx context.Context, key string, body []byte) error {
	d.mu.Lock()
	d.calls++
	call := d.calls
	d.mu.Unlock()
	if call == 1 {
		close(d.firstStarted)
		<-d.firstMayFail
		return errors.New("storage failed")
	}
	err := d.memoryProofBytes.Put(ctx, key, body)
	if call == 2 && d.afterSecond != nil {
		d.afterSecond()
	}
	return err
}
