//go:build integration

package adapters

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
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
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/verify"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func freshVerifyDB(t *testing.T) (*pgxpool.Pool, ClaimStore, ProofStore, string) {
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
	name := fmt.Sprintf("verify_test_%d", time.Now().UnixNano())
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
	if err := pool.QueryRow(ctx, "INSERT INTO directory_stations (id, display_name) VALUES (gen_random_uuid(), 'Posto Verifica') RETURNING id::text").Scan(&stationID); err != nil {
		t.Fatalf("seed station: %v", err)
	}
	return pool, ClaimStore{Q: queries}, ProofStore{Q: queries}, stationID
}

type memoryBytes struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (m *memoryBytes) Put(_ context.Context, key string, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.objects == nil {
		m.objects = map[string][]byte{}
	}
	m.objects[key] = body
	return nil
}

func (m *memoryBytes) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func (m *memoryBytes) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	body, ok := m.objects[key]
	if !ok {
		return nil, fmt.Errorf("missing object")
	}
	return body, nil
}

func syntheticPKI(t *testing.T) (leafPEM, caPEM []byte, roots *x509.CertPool, at time.Time) {
	t.Helper()
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ca key: %v", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(21), Subject: pkix.Name{CommonName: "INT-TEST Root"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0),
		IsCA: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("ca: %v", err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("parse ca: %v", err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("leaf key: %v", err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(22), Subject: pkix.Name{CommonName: "INT-TEST Signer"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(0, 6, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageEmailProtection},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("leaf: %v", err)
	}
	roots = x509.NewCertPool()
	roots.AddCert(ca)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		roots, now
}

type knownGoodRevocation struct{}

func (knownGoodRevocation) Revoked(string) (bool, bool) { return false, true }

// verifiableProof stores one document that the synthetic certificates accept.
func verifiableProof(t *testing.T) (*pgxpool.Pool, application.VerifyPorts, application.Proof) {
	t.Helper()
	pool, claimStore, proofStore, stationID := freshVerifyDB(t)
	transactions := Transactions{Pool: pool}
	ctx := context.Background()
	n := 0
	newID := func() (string, error) {
		n++
		return fmt.Sprintf("00000000-0000-4000-8000-%012d", n), nil
	}
	clock := func() time.Time { return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC) }
	claimPorts := application.ClaimPorts{
		Store: claimStore, Tx: transactions, Clock: clock, NewID: newID,
		OperatorOf: func(context.Context, string) (string, string, bool, error) {
			return "04218406000104", "registry", true, nil
		},
	}
	claim, created, err := application.OpenClaim(ctx, claimPorts, "11111111-1111-4111-8111-111111111111", stationID, "administrator", []string{"profile.edit"}, "verify-int-1")
	if err != nil || !created {
		t.Fatalf("open = %+v, %v, %v", claim, created, err)
	}
	declaration, err := claimStore.ActiveDeclaration(ctx, claim.ID)
	if err != nil {
		t.Fatalf("declaration: %v", err)
	}
	// The signed document embeds the exact declaration text, exactly
	// as operator extraction would deliver it.
	doc := append([]byte("%PDF-1.7\n"), []byte(declaration.Declaration)...)
	doc = append(doc, make([]byte, 128)...)
	leafPEM, caPEM, roots, at := syntheticPKI(t)
	_ = at
	proofPorts := application.ProofPorts{
		Proofs: proofStore, Claims: claimStore, Tx: transactions,
		Clock: clock, NewID: newID, Bytes: &memoryBytes{},
	}
	proof, created, err := application.SubmitProof(ctx, proofPorts, "11111111-1111-4111-8111-111111111111", claim.ID, declaration.ID, "autorizacao.pdf", "application/pdf", "authorization", doc)
	if err != nil || !created {
		t.Fatalf("submit = %+v, %v, %v", proof, created, err)
	}
	verifyPorts := application.VerifyPorts{
		Proofs: proofStore, Claims: claimStore, Tx: transactions,
		Bytes:   proofPorts.Bytes.(*memoryBytes),
		Roots:   func() (*x509.CertPool, error) { return roots, nil },
		Revoker: knownGoodRevocation{},
		Clock:   clock,
		Certs: func(context.Context, string) ([][]byte, error) {
			return [][]byte{leafPEM, caPEM}, nil
		},
	}
	return pool, verifyPorts, proof
}

func TestVerifyIntegrationValidatesAndConsumes(t *testing.T) {
	_, verifyPorts, proof := verifiableProof(t)
	ctx, proofStore := context.Background(), verifyPorts.Proofs
	result, err := application.VerifyProof(ctx, verifyPorts, proof.ID)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if result.Outcome != verify.OutcomeValid {
		t.Fatalf("result = %+v (synthetic PKI proves logic, not real trust)", result)
	}
	stored, err := proofStore.GetProof(ctx, proof.ID)
	if err != nil || stored.Status != "verified" {
		t.Fatalf("stored = %+v, err = %v", stored, err)
	}
}

// A result ends the declaration and stamps the document together. When one of
// them, or the request, closed during the verification, nothing changes.
func TestVerifyIntegrationChangesBothOrNothing(t *testing.T) {
	pool, ports, proof := verifiableProof(t)
	ctx, certs := context.Background(), ports.Certs
	state := func() (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT concat_ws(' ', c.state, d.state, d.attempts, p.status) FROM claim_proofs p JOIN claim_declarations d ON d.id = p.declaration_id JOIN profile_claims c ON c.id = p.claim_id WHERE p.id = $1::uuid`, proof.ID).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for change, check := range map[string]struct{ undo, meanwhile string }{
		`UPDATE claim_proofs SET status = 'expired'`:         {`UPDATE claim_proofs SET status = 'received'`, "in_review active 0 expired"},
		`UPDATE claim_declarations SET state = 'superseded'`: {`UPDATE claim_declarations SET state = 'active'`, "in_review superseded 0 received"},
		`UPDATE profile_claims SET state = 'cancelled'`:      {`UPDATE profile_claims SET state = 'in_review'`, "cancelled active 0 received"},
	} {
		for _, known := range []bool{true, false} {
			ports.Revoker = serialAnswers(known)
			ports.Certs = func(ctx context.Context, id string) ([][]byte, error) {
				if _, err := pool.Exec(ctx, change); err != nil {
					t.Error(err)
				}
				return certs(ctx, id)
			}
			if !known && check.meanwhile == "in_review active 0 expired" {
				continue // an open answer only counts the attempt of the declaration
			}
			if _, err := application.VerifyProof(ctx, ports, proof.ID); !errors.Is(err, application.ErrVerifyProofClosed) {
				t.Errorf("%s, known %v: %v", change, known, err)
			}
			if got := state(); got != check.meanwhile {
				t.Errorf("%s, known %v: left %q", change, known, got)
			}
			if _, err := pool.Exec(ctx, check.undo); err != nil {
				t.Fatal(err)
			}
		}
	}
	ports.Certs, ports.Revoker = certs, serialAnswers(false)
	for attempt := 1; attempt <= domain.MaxProofAttempts; attempt++ {
		want, stored := verify.OutcomeIndeterminate, fmt.Sprintf("in_review active %d received", attempt)
		if attempt == domain.MaxProofAttempts {
			want, stored = verify.OutcomeInvalid, fmt.Sprintf("in_review expired %d rejected", attempt)
		}
		result, err := application.VerifyProof(ctx, ports, proof.ID)
		if got := state(); err != nil || result.Outcome != want || got != stored {
			t.Fatalf("attempt %d: %+v, %v, %q", attempt, result, err, got)
		}
	}
}

// serialAnswers says about every certificate that it is good, or nothing.
type serialAnswers bool

func (s serialAnswers) Revoked(string) (revoked, known bool) { return false, bool(s) }
