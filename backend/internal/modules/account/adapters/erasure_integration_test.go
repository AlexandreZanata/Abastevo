//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

func TestAccountErasureRecoversWithoutSessionOnSQL(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := context.Background()
	store := svc.Store.(*PGStore)
	svc.RequestErasure = func(context.Context, string, []string) error { return errors.New("queue unavailable") }
	svc.RequestBillingExit = func(context.Context, string) error { return nil }
	acc, err := svc.CreateKeyAccount(ctx, "recoveryowner")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := store.BindContributor(ctx, domain.ContributorBinding{AccountID: acc.Account.ID, ContributorID: fmt.Sprintf("contributor-%d", i), KeyFingerprint: fmt.Sprintf("fp-%d", i), BoundAt: clock.NowUnix()}, testUUID(800+i)); err != nil {
			t.Fatal(err)
		}
	}
	receipt, err := svc.DeleteAccount(ctx, acc.Account.ID)
	if err != nil || !receipt.ErasureRequested {
		t.Fatal(receipt, err)
	}
	if stored, found, err := store.GetAccount(ctx, acc.Account.ID); err != nil || !found || stored.Status != domain.StatusDeleted {
		t.Fatal("account revocation lost", stored, found, err)
	}

	// Process restart: no caller session or in-memory state is used.
	restarted := NewPGStore(store.pool)
	var claims atomic.Int32
	var wg sync.WaitGroup
	var winner application.ErasureClaim
	var mu sync.Mutex
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, ok, err := restarted.ClaimErasure(ctx, testUUID(900+i), clock.NowUnix())
			if err != nil {
				t.Error(err)
			}
			if ok {
				claims.Add(1)
				mu.Lock()
				winner = c
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if claims.Load() != 1 {
		t.Fatalf("concurrent claims=%d", claims.Load())
	}
	// Failure releases a delayed intent, not a false completion.
	if err := restarted.FinishErasure(ctx, winner, false, clock.NowUnix()); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := restarted.ClaimErasure(ctx, testUUID(950), clock.NowUnix()); err != nil || ok {
		t.Fatal("retry delay", ok, err)
	}
	clock.advance(time.Minute)
	next, ok, err := restarted.ClaimErasure(ctx, testUUID(951), clock.NowUnix())
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := restarted.FinishErasure(ctx, winner, true, clock.NowUnix()); err == nil {
		t.Fatal("stale nonce acknowledged")
	}
	if err := restarted.FinishErasure(ctx, next, true, clock.NowUnix()); err != nil {
		t.Fatal(err)
	}
	erased := next.ContributorID
	next, ok, err = restarted.ClaimErasure(ctx, testUUID(952), clock.NowUnix())
	if err != nil || !ok || next.ContributorID == "" || next.ContributorID == erased {
		t.Fatal("remaining scope lost", next, ok, err)
	}
	// A crash leaves the lease reclaimable; expired acknowledgement refuses.
	clock.advance(121 * time.Second)
	replacement, ok, err := restarted.ClaimErasure(ctx, testUUID(953), clock.NowUnix())
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := restarted.FinishErasure(ctx, next, true, clock.NowUnix()); err == nil {
		t.Fatal("expired lease acknowledged")
	}
	if err := restarted.FinishErasure(ctx, replacement, true, clock.NowUnix()); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := restarted.ClaimErasure(ctx, testUUID(954), clock.NowUnix()); err != nil || ok {
		t.Fatal("completed account replayed", ok, err)
	}
	var done bool
	if err := store.pool.QueryRow(ctx, "SELECT completed_at IS NOT NULL FROM account_erasure_requests WHERE account_id=$1", acc.Account.ID).Scan(&done); err != nil || !done {
		t.Fatal(done, err)
	}
}

func TestAccountErasureBindingFreeRecoveryOnSQL(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := context.Background()
	store := svc.Store.(*PGStore)
	svc.RequestErasure = func(context.Context, string, []string) error { return errors.New("dispatch down") }
	svc.RequestBillingExit = func(context.Context, string) error { return nil }
	acc, err := svc.CreateKeyAccount(ctx, "bindingfreeowner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteAccount(ctx, acc.Account.ID); err != nil {
		t.Fatal(err)
	}
	calls := 0
	fail := true
	n := 1000
	recovery := application.ErasureRecovery{Store: NewPGStore(store.pool), Now: func() time.Time { return time.Unix(clock.NowUnix(), 0) }, NewNonce: func() (string, error) { n++; return testUUID(n), nil }, EraseFeedback: func(context.Context, string) error {
		calls++
		if fail {
			return errors.New("feedback down")
		}
		return nil
	}, EraseContributor: func(context.Context, string, string) error { t.Fatal("no binding expected"); return nil }}
	if err := recovery.Reconcile(ctx); err == nil {
		t.Fatal("scope failure hidden")
	}
	fail = false
	clock.advance(time.Minute)
	if err := recovery.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if err := recovery.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("binding-free intent lost or replayed", calls)
	}
}

// deletedAccount leaves one deleted account with its open erasure request and
// one contributor to erase per audit number.
func deletedAccount(t *testing.T, svc *application.Service, clock *integClock, alias string, audits ...int) string {
	t.Helper()
	ctx := context.Background()
	acc, err := svc.CreateKeyAccount(ctx, alias)
	if err != nil {
		t.Fatal(err)
	}
	for i, audit := range audits {
		name := fmt.Sprintf("%s-%d", alias, i)
		if _, err := svc.Store.(*PGStore).BindContributor(ctx, domain.ContributorBinding{AccountID: acc.Account.ID, ContributorID: name, KeyFingerprint: "fp-" + name, BoundAt: clock.NowUnix()}, testUUID(audit)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.DeleteAccount(ctx, acc.Account.ID); err != nil {
		t.Fatal(err)
	}
	return acc.Account.ID
}

// An identity whose erasure keeps failing never holds the other identities of
// its account, nor the request of another account.
func TestAccountErasureNeverWaitsForAFailingIdentityOnSQL(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := context.Background()
	store := svc.Store.(*PGStore)
	svc.RequestErasure = func(context.Context, string, []string) error { return nil }
	svc.RequestBillingExit = func(context.Context, string) error { return nil }
	stuck := deletedAccount(t, svc, clock, "stuckowner", 2101, 2102, 2103)
	clock.advance(time.Second)
	other := deletedAccount(t, svc, clock, "otherowner", 2104)

	failure := errors.New("identity keeps failing")
	broken, erased, nonces := "stuckowner-0", map[string]bool{}, 3000
	recovery := application.ErasureRecovery{
		Store: store, Now: func() time.Time { return time.Unix(clock.NowUnix(), 0) },
		NewNonce:      func() (string, error) { nonces++; return testUUID(nonces), nil },
		EraseFeedback: func(context.Context, string) error { return nil },
		EraseContributor: func(_ context.Context, _, contributor string) error {
			if contributor == broken {
				return failure
			}
			erased[contributor] = true
			return nil
		},
	}
	completed := func(account string) (done bool) {
		t.Helper()
		if err := store.pool.QueryRow(ctx, "SELECT completed_at IS NOT NULL FROM account_erasure_requests WHERE account_id=$1", account).Scan(&done); err != nil {
			t.Fatal(err)
		}
		return done
	}
	for pass := 0; pass < 40 && len(erased) < 3; pass++ {
		if err := recovery.Reconcile(ctx); err != nil && !errors.Is(err, failure) {
			t.Fatal(err)
		}
		clock.advance(time.Minute)
	}
	if len(erased) != 3 || !completed(other) {
		t.Fatalf("erased %v beside a failing identity, other account completed %v", erased, completed(other))
	}
	if completed(stuck) {
		t.Fatal("the account completed with an identity still to erase")
	}
	// The failing one is only postponed: its account ends once it is erased.
	broken = ""
	if err := recovery.Reconcile(ctx); err != nil || !erased["stuckowner-0"] || !completed(stuck) {
		t.Fatal(erased, completed(stuck), err)
	}
}

// A part of the account that keeps failing never holds its identities: each one
// is erased and recorded, and only the request of the account stays open.
func TestAccountErasureErasesEveryIdentityBesideAFailingScopeOnSQL(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := context.Background()
	store := svc.Store.(*PGStore)
	svc.RequestErasure = func(context.Context, string, []string) error { return nil }
	svc.RequestBillingExit = func(context.Context, string) error { return nil }
	account := deletedAccount(t, svc, clock, "scopeowner", 2201, 2202, 2203)
	failure, erased, nonces := errors.New("feedback down"), map[string]int{}, 5000
	recovery := application.ErasureRecovery{
		Store: store, Now: func() time.Time { return time.Unix(clock.NowUnix(), 0) },
		NewNonce:      func() (string, error) { nonces++; return testUUID(nonces), nil },
		EraseFeedback: func(context.Context, string) error { return failure },
		EraseContributor: func(_ context.Context, _, contributor string) error {
			erased[contributor]++
			return nil
		},
	}
	state := func() (left int, completed bool) {
		t.Helper()
		if err := store.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM account_erasure_intents WHERE account_id=$1 AND completed_at IS NULL), completed_at IS NOT NULL
			FROM account_erasure_requests WHERE account_id=$1`, account).Scan(&left, &completed); err != nil {
			t.Fatal(err)
		}
		return left, completed
	}
	for range 4 {
		if err := recovery.Reconcile(ctx); !errors.Is(err, failure) {
			t.Fatal(err)
		}
		clock.advance(time.Minute)
	}
	if left, completed := state(); left != 0 || completed || len(erased) != 3 {
		t.Fatalf("erased %v, %d identities left, completed %v", erased, left, completed)
	}
	recovery.EraseFeedback = func(context.Context, string) error { return nil }
	if err := recovery.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, completed := state(); !completed {
		t.Fatal("the request must end with its last scope")
	}
	for identity, times := range erased {
		if times != 1 {
			t.Errorf("%s was erased %d times", identity, times)
		}
	}
}

// One run goes past a failing request to the next one due.
func TestAccountErasureRunServesTheNextRequestAfterAFailureOnSQL(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := context.Background()
	store := svc.Store.(*PGStore)
	svc.RequestErasure = func(context.Context, string, []string) error { return nil }
	svc.RequestBillingExit = func(context.Context, string) error { return nil }
	stuck := deletedAccount(t, svc, clock, "firstowner")
	clock.advance(time.Second)
	other := deletedAccount(t, svc, clock, "secondowner")
	failure, attempts, nonces := errors.New("feedback down"), map[string]int{}, 4000
	recovery := application.ErasureRecovery{
		Store: store, Now: func() time.Time { return time.Unix(clock.NowUnix(), 0) },
		NewNonce: func() (string, error) { nonces++; return testUUID(nonces), nil },
		EraseFeedback: func(_ context.Context, account string) error {
			attempts[account]++
			if account == stuck {
				return failure
			}
			return nil
		},
		EraseContributor: func(context.Context, string, string) error { t.Fatal("no binding expected"); return nil },
	}
	if err := recovery.Reconcile(ctx); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if attempts[stuck] != 1 || attempts[other] != 1 {
		t.Fatalf("attempts in one run: failing %d, next %d, want 1 and 1", attempts[stuck], attempts[other])
	}
	var open []string
	if err := store.pool.QueryRow(ctx, "SELECT array_agg(account_id::text) FROM account_erasure_requests WHERE completed_at IS NULL").Scan(&open); err != nil || len(open) != 1 || open[0] != stuck {
		t.Fatal("requests still open", open, err)
	}
}

func TestAccountErasureUpgradeBackfillsBindingFreeOnSQL(t *testing.T) {
	before, target := fstest.MapFS{}, fstest.MapFS{}
	files, err := fs.Glob(dbmigrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if name > "000063_account_erasure_recovery.sql" {
			continue
		}
		raw, err := fs.ReadFile(dbmigrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		target[name] = &fstest.MapFile{Data: raw}
		if name < "000063_account_erasure_recovery.sql" {
			before[name] = &fstest.MapFile{Data: raw}
		}
	}
	svc, _, _ := freshServiceSchema(t, before)
	store := svc.Store.(*PGStore)
	ctx := context.Background()
	id := testUUID(1800)
	if _, err := store.pool.Exec(ctx, "INSERT INTO accounts(id,alias,status,created_at) VALUES($1,'erased-migration','deleted',now())", id); err != nil {
		t.Fatal(err)
	}
	applied, err := migratetest.Apply(ctx, store.pool.Config().ConnString(), target)
	if err != nil || len(applied) != 1 || applied[0] != "000063" {
		t.Fatal(applied, err)
	}
	claim, ok, err := store.ClaimErasure(ctx, testUUID(1801), time.Now().Unix()+60)
	if err != nil || !ok || claim.AccountID != id || claim.ContributorID != "" {
		t.Fatal(claim, ok, err)
	}
	if applied, err := migratetest.Apply(ctx, store.pool.Config().ConnString(), target); err != nil || len(applied) != 0 {
		t.Fatal(applied, err)
	}
}
