//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters/oidc"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

const linkAudience = "anpfuel-backend"

type linkService struct {
	svc    *application.Service
	clock  *integClock
	pool   *pgxpool.Pool
	google oidc.StubIssuer
	apple  oidc.StubIssuer
	nonces *PGNonces
	// sessions holds the session each signup opened, by account.
	sessions map[string]application.Session
}

func freshLinkService(t *testing.T) *linkService {
	t.Helper()
	adminDSN := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if adminDSN == "" {
		adminDSN = "postgres://anpfuel:anpfuel@127.0.0.1:5434/anpfuel?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("integration database unreachable: %v", err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("account_link_test_%d", time.Now().UnixNano())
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
	dsn := u.String()
	applied, err := migratetest.Apply(ctx, dsn, dbmigrations.Files)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, want := range []string{"000020", "000021"} {
		found := false
		for _, v := range applied {
			if v == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("migration %s missing from %v", want, applied)
		}
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)

	clock := &integClock{now: 1_800_000_000}
	google, err := oidc.NewStubIssuer("https://accounts.google.com", "RS256")
	if err != nil {
		t.Fatal(err)
	}
	apple, err := oidc.NewStubIssuer("https://appleid.apple.com", "ES256")
	if err != nil {
		t.Fatal(err)
	}
	nonces := NewPGNonces(pool)
	verifier := &oidc.Verifier{
		Clock:    func() time.Time { return time.Unix(1_800_000_000, 0) },
		Issuers:  map[string]string{"google": "https://accounts.google.com", "apple": "https://appleid.apple.com"},
		Audience: linkAudience,
		Keys: oidc.NewMemKeys(map[string]oidc.StubIssuer{
			"https://accounts.google.com": google,
			"https://appleid.apple.com":   apple,
		}),
		Nonces:   nonces,
		Skew:     120 * time.Second,
		CacheTTL: time.Hour,
	}
	codes := []string{"482916", "111111", "222222", "333333", "444444", "555555", "666666"}
	var ci, gi, tn, an int
	// The bind race test drives these stub generators from 16
	// goroutines; guard the counters so the harness itself stays
	// race-clean under -race (production uniqueness still comes
	// from the database, never from these fakes).
	var genMu sync.Mutex
	svc := &application.Service{
		Clock:       clock,
		Hasher:      domain.SHA256Hasher{},
		Mail:        &integMail{},
		MailEnabled: true,
		Store:       NewPGStore(pool),
		RequestErasure: func(_ context.Context, _ string, _ []string) error {
			return nil
		},
		RequestBillingExit: func(_ context.Context, _ string) error { return nil },
		Verifier:           verifier,
		CodeGen: func() (string, error) {
			genMu.Lock()
			defer genMu.Unlock()
			c := codes[ci%len(codes)]
			ci++
			return c, nil
		},
		TokenGen: func() (string, error) {
			genMu.Lock()
			defer genMu.Unlock()
			tn++
			return fmt.Sprintf("tok-%d", tn), nil
		},
		AliasGen: func() (string, error) {
			genMu.Lock()
			defer genMu.Unlock()
			an++
			return fmt.Sprintf("alias-%d", an), nil
		},
		IDGen: func() (string, error) {
			genMu.Lock()
			defer genMu.Unlock()
			gi++
			return testUUID(gi), nil
		},
	}
	return &linkService{svc: svc, clock: clock, pool: pool, google: google, apple: apple, nonces: nonces, sessions: map[string]application.Session{}}
}

func (f *linkService) signup(t *testing.T, address, code string) string {
	t.Helper()
	ctx := context.Background()
	if err := f.svc.RequestCode(ctx, address); err != nil {
		t.Fatalf("RequestCode: %v", err)
	}
	auth, err := f.svc.ConsumeCode(ctx, address, code)
	if err != nil {
		t.Fatalf("ConsumeCode: %v", err)
	}
	f.sessions[auth.Account.ID] = auth.Session
	return auth.Account.ID
}

// link binds a provider with the session the account's signup opened.
func (f *linkService) link(ctx context.Context, accountID, provider, token, nonce string) error {
	session := f.sessions[accountID]
	_, err := f.svc.LinkProvider(ctx, session.FamilyID, session.AccessToken, provider, token, linkAudience, nonce)
	return err
}

func (f *linkService) googleToken(t *testing.T, sub, email, nonce string) string {
	t.Helper()
	now := time.Unix(1_800_000_000, 0)
	tok, err := f.google.Token(sub, email, linkAudience, nonce, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (f *linkService) appleToken(t *testing.T, sub, email, nonce string) string {
	t.Helper()
	now := time.Unix(1_800_000_000, 0)
	tok, err := f.apple.Token(sub, email, linkAudience, nonce, now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestPGLinkBothProvidersHappy(t *testing.T) {
	f := freshLinkService(t)
	ctx := context.Background()
	accountID := f.signup(t, "link-a@example.invalid", "482916")

	if err := f.link(ctx, accountID, "google", f.googleToken(t, "user-123", "user@example.com", "n-pg-1"), "n-pg-1"); err != nil {
		t.Fatalf("link google: %v", err)
	}
	if err := f.link(ctx, accountID, "apple", f.appleToken(t, "opaque-apple-001", "relay@privaterelay.appleid.com", "n-pg-2"), "n-pg-2"); err != nil {
		t.Fatalf("link apple: %v", err)
	}
	links, err := f.svc.ListProviders(ctx, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 2 {
		t.Errorf("want 2 links, got %d", len(links))
	}
	emails := map[string]string{"google": "user@example.com", "apple": "relay@privaterelay.appleid.com"}
	for _, link := range links {
		if link.AccountID != accountID || link.Email != emails[link.Provider] {
			t.Errorf("link must keep the verified address of its token, got %+v", link)
		}
	}
}

func TestPGLinkCrossAccountRefused(t *testing.T) {
	f := freshLinkService(t)
	ctx := context.Background()
	accountA := f.signup(t, "cross-a@example.invalid", "482916")
	accountB := f.signup(t, "cross-b@example.invalid", "111111")

	if err := f.link(ctx, accountA, "google", f.googleToken(t, "shared-sub-1", "", "n-pg-cross-1"), "n-pg-cross-1"); err != nil {
		t.Fatalf("link A: %v", err)
	}
	err := f.link(ctx, accountB, "google", f.googleToken(t, "shared-sub-1", "", "n-pg-cross-2"), "n-pg-cross-2")
	if !errors.Is(err, domain.ErrLinkCrossAccount) {
		t.Errorf("cross-account must refuse, got %v", err)
	}
}

func TestPGUnlinkLastMethodRefused(t *testing.T) {
	f := freshLinkService(t)
	ctx := context.Background()

	// Email-backed account keeps email after unlinking its only provider.
	accountID := f.signup(t, "unlink-a@example.invalid", "482916")
	if err := f.link(ctx, accountID, "google", f.googleToken(t, "unlink-sub-1", "", "n-pg-unlink-1"), "n-pg-unlink-1"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.UnlinkProvider(ctx, accountID, "google"); err != nil {
		t.Errorf("unlink with email remaining must succeed, got %v", err)
	}

	// Bare provider-only account: signed in, without any email address row.
	bareID := f.signup(t, "bare-a@example.invalid", "111111")
	if _, err := f.pool.Exec(ctx, `DELETE FROM account_addresses WHERE account_id = $1`, bareID); err != nil {
		t.Fatalf("leave the account without an address: %v", err)
	}
	if err := f.link(ctx, bareID, "google", f.googleToken(t, "bare-sub-1", "", "n-pg-bare-1"), "n-pg-bare-1"); err != nil {
		t.Fatalf("link bare: %v", err)
	}
	if err := f.svc.UnlinkProvider(ctx, bareID, "google"); !errors.Is(err, domain.ErrLastLoginMethod) {
		t.Errorf("last method unlink must refuse, got %v", err)
	}
}

func TestPGNonceReplayAcrossProcesses(t *testing.T) {
	f := freshLinkService(t)
	ctx := context.Background()
	accountA := f.signup(t, "replay-a@example.invalid", "482916")
	accountB := f.signup(t, "replay-b@example.invalid", "111111")

	tok := f.googleToken(t, "replay-sub-1", "", "n-pg-replay-1")
	if err := f.link(ctx, accountA, "google", tok, "n-pg-replay-1"); err != nil {
		t.Fatalf("first link: %v", err)
	}
	// Second verifier sharing the same DB nonce ledger but fresh cache.
	second := &oidc.Verifier{
		Clock:    func() time.Time { return time.Unix(1_800_000_000, 0) },
		Issuers:  map[string]string{"google": "https://accounts.google.com", "apple": "https://appleid.apple.com"},
		Audience: linkAudience,
		Keys: oidc.NewMemKeys(map[string]oidc.StubIssuer{
			"https://accounts.google.com": f.google,
			"https://appleid.apple.com":   f.apple,
		}),
		Nonces:   f.nonces,
		Skew:     120 * time.Second,
		CacheTTL: time.Hour,
	}
	if _, err := second.Verify(ctx, "google", tok, linkAudience, "n-pg-replay-1"); !errors.Is(err, domain.ErrOIDCNonceReused) {
		t.Errorf("DB nonce replay across processes must be nonce-reused, got %v", err)
	}
	// Direct ledger check converges too.
	ok, err := f.svc.Store.TryConsumeNonce(ctx, "n-pg-replay-1", 1_800_000_000)
	if err != nil || ok {
		t.Errorf("consumed DB nonce must refuse, ok=%v err=%v", ok, err)
	}
	_ = accountB
}

func TestPGRotationAgainstDBNonces(t *testing.T) {
	f := freshLinkService(t)
	ctx := context.Background()
	accountID := f.signup(t, "rot-a@example.invalid", "482916")

	rotated, err := oidc.NewStubIssuer("https://accounts.google.com", "RS256")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	tok, err := rotated.Token("user-123", "", linkAudience, "n-pg-rot-1", now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.link(ctx, accountID, "google", tok, "n-pg-rot-1"); !errors.Is(err, domain.ErrOIDCUnknownIssuer) {
		t.Errorf("rotated key must fail unknown-issuer, got %v", err)
	}
}

// lockWaiters waits until want statements of this test database wait for a
// lock, so a race test starts from a known interleaving. It also returns when
// one of the results arrives, because that statement did not wait.
func (f *linkService) lockWaiters(t *testing.T, want int, results ...chan error) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		waiting := f.count(t, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`)
		if waiting >= want || slices.ContainsFunc(results, func(c chan error) bool { return len(c) > 0 }) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("want %d statements waiting for a lock, got %d", want, waiting)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Two removals at once on an account whose only login methods are Google and
// Apple: the second one must decide on what the first one left.
func TestConcurrentUnlinkKeepsOneLoginMethod(t *testing.T) {
	f := freshLinkService(t)
	ctx := context.Background()
	accountID := testUUID(9101)
	if _, err := f.pool.Exec(ctx, `INSERT INTO accounts (id, alias, status, created_at) VALUES ($1, 'synthetic-unlink', 'active', now())`, accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO account_provider_links (account_id, provider, issuer, subject, email, linked_at) VALUES
		($1, 'google', 'https://accounts.google.com', 'unlink-race-google', '', now()),
		($1, 'apple', 'https://appleid.apple.com', 'unlink-race-apple', '', now())`, accountID); err != nil {
		t.Fatal(err)
	}

	// Holding both link rows stops each removal just before its delete.
	hold, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM account_provider_links WHERE account_id = $1 FOR UPDATE`, accountID); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, provider := range []string{"google", "apple"} {
		go func() { results <- f.svc.UnlinkProvider(ctx, accountID, provider) }()
	}
	f.lockWaiters(t, 2)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	removed, refused := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			removed++
		case errors.Is(err, domain.ErrLastLoginMethod):
			refused++
		default:
			t.Errorf("unexpected verdict: %v", err)
		}
	}
	if removed != 1 || refused != 1 {
		t.Errorf("want one removal and one refusal, got %d and %d", removed, refused)
	}
	if left := f.count(t, `SELECT count(*) FROM account_provider_links WHERE account_id = $1`, accountID); left != 1 {
		t.Errorf("want one login method left, got %d", left)
	}
}

// A link that starts while the account is being deleted waits for the deletion
// and is refused, so the provider identity stays free for a new account.
func TestLinkProviderRacingAccountDeletionLeavesNoLink(t *testing.T) {
	f := freshLinkService(t)
	ctx := context.Background()
	accountID := f.signup(t, "link-deletion@example.invalid", "482916")

	// The deletion drops the provider links before the account keys. This lock
	// stops it between the two, before its commit.
	hold, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `LOCK TABLE account_key_credentials IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	deleted, linked := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := f.svc.DeleteAccount(ctx, accountID)
		deleted <- err
	}()
	f.lockWaiters(t, 1, deleted)
	token := f.googleToken(t, "deletion-race-sub", "", "n-pg-deletion-race")
	go func() { linked <- f.link(ctx, accountID, "google", token, "n-pg-deletion-race") }()
	f.lockWaiters(t, 2, linked)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if err := <-deleted; err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if err := <-linked; !errors.Is(err, domain.ErrAccountDeleted) {
		t.Errorf("link must be refused as account deleted, got %v", err)
	}
	if left := f.count(t, `SELECT count(*) FROM account_provider_links WHERE account_id = $1`, accountID); left != 0 {
		t.Errorf("want no provider link on the deleted account, got %d", left)
	}
}
