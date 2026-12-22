//go:build integration

package adapters_test

import (
	"errors"
	"io/fs"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	accdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// The company web app signs in with a company_web account family and
// exchanges it at once for the company cookie. The exchange consumes that
// family, so repeated web sign-ins never exhaust the account session budget,
// while Android's standard families keep their rotating behaviour.

func companyWebAuth(t *testing.T, f *fixture) account.AuthResult {
	t.Helper()
	auth, err := f.accounts.LoginWithKeyPurpose(t.Context(), f.key, accdomain.SessionPurposeCompanyWeb)
	if err != nil {
		t.Fatal(err)
	}
	return auth
}

func familyAccessExpiry(t *testing.T, f *fixture, family string) time.Time {
	t.Helper()
	var expires time.Time
	if err := f.db.Admin.QueryRow(t.Context(), "SELECT access_expires FROM account_session_families WHERE id=$1", family).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	return expires
}

func liveFamilies(t *testing.T, f *fixture) int {
	t.Helper()
	n, err := f.accounts.Store.CountLiveFamiliesByAccount(t.Context(), f.auth.Account.ID, f.clock.NowUnix())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCompanyWebSignInsNeverExhaustTheAccountBudget(t *testing.T) {
	f := setup(t)
	var last app.Result
	for i := range 15 {
		auth := companyWebAuth(t, f)
		result, err := f.service.Login(t.Context(), auth.Session.FamilyID, auth.Session.AccessToken, last.Token)
		if err != nil {
			t.Fatalf("company sign-in %d: %v", i+1, err)
		}
		last = result
	}
	if got := liveFamilies(t, f); got != 1 {
		t.Fatalf("live families after 15 company web sign-ins = %d, want only the standard setup family", got)
	}
	if _, err := f.service.Authenticate(t.Context(), last.Token, last.CSRF, false); err != nil {
		t.Fatal("latest company session stopped working", err)
	}
	// The whole standard budget is still available to the apps.
	for i := 1; i < accdomain.MaxLiveSessionsPerAccount; i++ {
		if _, err := f.accounts.LoginWithKey(t.Context(), f.key); err != nil {
			t.Fatalf("standard login %d after company web sign-ins: %v", i+1, err)
		}
	}
	if _, err := f.accounts.LoginWithKey(t.Context(), f.key); !errors.Is(err, accdomain.ErrSessionBudgetExhausted) {
		t.Fatal("standard budget changed", err)
	}
}

func TestCompanyWebFamilyIsSingleUseNeverRefreshesAndKeepsItsCompanySession(t *testing.T) {
	f := setup(t)
	auth := companyWebAuth(t, f)
	issued := familyAccessExpiry(t, f, auth.Session.FamilyID)
	result, err := f.service.Login(t.Context(), auth.Session.FamilyID, auth.Session.AccessToken, "")
	if err != nil {
		t.Fatal(err)
	}
	if consumed := familyAccessExpiry(t, f, auth.Session.FamilyID); !consumed.Before(f.clock.Time()) || !consumed.Before(issued) {
		t.Fatalf("company web access window not ended: %v (issued %v, now %v)", consumed, issued, f.clock.Time())
	}
	if _, err := f.service.Login(t.Context(), auth.Session.FamilyID, auth.Session.AccessToken, ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatal("company web access token exchanged twice", err)
	}
	if _, err := f.accounts.ValidateAccess(t.Context(), auth.Session.FamilyID, auth.Session.AccessToken); err == nil {
		t.Fatal("consumed company web access token still proves the account")
	}
	if _, err := f.accounts.Refresh(t.Context(), auth.Session.FamilyID, auth.Session.RefreshToken); !errors.Is(err, accdomain.ErrSessionInvalid) {
		t.Fatal("company web family refreshed", err)
	}
	// The company session outlives the single-use family access window.
	f.clock.advance(time.Duration(accdomain.SessionAccessTTLSeconds+60) * time.Second)
	before := seen(t, f, result.Row.ID)
	if _, err := f.service.Peek(t.Context(), result.Token, result.CSRF); err != nil {
		t.Fatal("company session read failed after family consumption", err)
	}
	if _, err := f.service.Authenticate(t.Context(), result.Token, result.CSRF, false); err != nil {
		t.Fatal("company session touch failed after family consumption", err)
	}
	if after := seen(t, f, result.Row.ID); !after.After(before) {
		t.Fatal("company session touch did not record activity", before, after)
	}
	n, _, err := f.store.PurgeExpired(t.Context(), f.clock.Time(), 500)
	if err != nil || n != 0 {
		t.Fatal("cleanup removed a live company session", n, err)
	}
	if _, err := f.service.Authenticate(t.Context(), result.Token, result.CSRF, false); err != nil {
		t.Fatal("company session lost after cleanup", err)
	}
}

func TestCompanyWebSessionEndsWithItsAccountFamily(t *testing.T) {
	for _, kind := range []string{"family", "account"} {
		t.Run(kind, func(t *testing.T) {
			f := setup(t)
			auth := companyWebAuth(t, f)
			result, err := f.service.Login(t.Context(), auth.Session.FamilyID, auth.Session.AccessToken, "")
			if err != nil {
				t.Fatal(err)
			}
			if kind == "family" {
				err = f.accounts.Store.RevokeFamily(t.Context(), auth.Session.FamilyID, f.clock.NowUnix())
			} else {
				err = f.accounts.RevokeAll(t.Context(), f.auth.Account.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.service.Authenticate(t.Context(), result.Token, result.CSRF, false); !errors.Is(err, domain.ErrUnauthorized) {
				t.Fatal("revoked company web family kept its company session", err)
			}
			if _, err := f.service.Peek(t.Context(), result.Token, result.CSRF); !errors.Is(err, domain.ErrUnauthorized) {
				t.Fatal("revoked company web family kept its company session readable", err)
			}
		})
	}
}

func TestParallelCompanyWebSignInsKeepTheBudgetInvariant(t *testing.T) {
	f := setup(t)
	const racers = 3 * accdomain.MaxLiveSessionsPerAccount
	start := make(chan struct{})
	type outcome struct {
		keyErr, loginErr, logoutErr error
	}
	outcomes := make([]outcome, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			auth, err := f.accounts.LoginWithKeyPurpose(t.Context(), f.key, accdomain.SessionPurposeCompanyWeb)
			if err != nil {
				outcomes[i].keyErr = err
				return
			}
			result, err := f.service.Login(t.Context(), auth.Session.FamilyID, auth.Session.AccessToken, "")
			if err != nil {
				outcomes[i].loginErr = err
				return
			}
			outcomes[i].logoutErr = f.service.Logout(t.Context(), result.Token, result.CSRF)
		}(i)
	}
	close(start)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("parallel company web sign-ins did not finish")
	}
	keyOK, companyOK := 0, 0
	for _, o := range outcomes {
		switch {
		case o.keyErr != nil:
			if !errors.Is(o.keyErr, accdomain.ErrSessionBudgetExhausted) {
				t.Fatal("unexpected key login failure", o.keyErr)
			}
		case o.loginErr != nil:
			keyOK++
			if !errors.Is(o.loginErr, domain.ErrRateLimited) {
				t.Fatal("unexpected company login failure", o.loginErr)
			}
		default:
			keyOK++
			companyOK++
			if o.logoutErr != nil {
				t.Fatal("company logout failed", o.logoutErr)
			}
		}
	}
	if companyOK == 0 {
		t.Fatal("no company web sign-in succeeded")
	}
	t.Logf("%d racers: %d company web families admitted, %d exchanged", racers, keyOK, companyOK)
	// Every unconsumed company web family still counts with the frozen
	// clock; the standard setup family always does.
	live := liveFamilies(t, f)
	if live != 1+keyOK-companyOK || live > accdomain.MaxLiveSessionsPerAccount {
		t.Fatalf("live families = %d with %d admitted and %d consumed; budget %d", live, keyOK, companyOK, accdomain.MaxLiveSessionsPerAccount)
	}
	var unconsumed int
	if err := f.db.Admin.QueryRow(t.Context(), `SELECT count(*) FROM account_session_families
		WHERE account_id=$1 AND purpose='company_web' AND access_expires>$2`, f.auth.Account.ID, f.clock.Time()).Scan(&unconsumed); err != nil {
		t.Fatal(err)
	}
	if unconsumed != keyOK-companyOK {
		t.Fatalf("unconsumed company web families = %d, want %d", unconsumed, keyOK-companyOK)
	}
	// Unconsumed families leave the budget when their access expires.
	f.clock.advance(time.Duration(accdomain.SessionAccessTTLSeconds) * time.Second)
	if got := liveFamilies(t, f); got != 1 {
		t.Fatalf("live families after access expiry = %d, want 1", got)
	}
	if _, err := f.accounts.LoginWithKey(t.Context(), f.key); err != nil {
		t.Fatal("standard login after parallel company web sign-ins", err)
	}
}

func TestStandardFamilyCompanyLoginIsNotConsumed(t *testing.T) {
	f := setup(t)
	issued := familyAccessExpiry(t, f, f.auth.Session.FamilyID)
	first := f.login(t, "")
	second := f.login(t, first.Token)
	if !familyAccessExpiry(t, f, f.auth.Session.FamilyID).Equal(issued) {
		t.Fatal("company login changed a standard family")
	}
	if _, err := f.accounts.ValidateAccess(t.Context(), f.auth.Session.FamilyID, f.auth.Session.AccessToken); err != nil {
		t.Fatal("company login consumed a standard access token", err)
	}
	refreshed, err := f.accounts.Refresh(t.Context(), f.auth.Session.FamilyID, f.auth.Session.RefreshToken)
	if err != nil {
		t.Fatal("company login blocked standard refresh", err)
	}
	if _, err := f.service.Authenticate(t.Context(), second.Token, second.CSRF, false); err != nil {
		t.Fatal("standard family company session stopped working", err)
	}
	f.auth.Session = refreshed
	if _, err := f.service.Login(t.Context(), refreshed.FamilyID, refreshed.AccessToken, second.Token); err != nil {
		t.Fatal("refreshed standard family could not sign in to the company plane", err)
	}
	if got := liveFamilies(t, f); got != 1 {
		t.Fatalf("live families = %d, want 1", got)
	}
}

func TestCompanyLoginAcrossSessionPurposeExpansion(t *testing.T) {
	const name = "000304_account_session_purpose.sql"
	previous := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "schema_min_supported" && entry.Name() >= name {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		previous[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	f := setupOn(t, orgtest.NewWithMigrations(t, previous))
	// The Android path works before the purpose column exists.
	android := f.login(t, "")
	if _, err := f.accounts.LoginWithKeyPurpose(t.Context(), f.key, accdomain.SessionPurposeCompanyWeb); err == nil {
		t.Fatal("company web family admitted without the purpose column")
	}
	raw, err := fs.ReadFile(migrations.Files, name)
	if err != nil {
		t.Fatal(err)
	}
	if applied, err := migratetest.Apply(t.Context(), f.db.AdminDSN, fstest.MapFS{name: &fstest.MapFile{Data: raw}}); err != nil || len(applied) != 1 {
		t.Fatal("purpose migration", applied, err)
	}
	if _, err := f.service.Authenticate(t.Context(), android.Token, android.CSRF, false); err != nil {
		t.Fatal("standard family company session lost across the migration", err)
	}
	android = f.login(t, android.Token)
	auth := companyWebAuth(t, f)
	web, err := f.service.Login(t.Context(), auth.Session.FamilyID, auth.Session.AccessToken, "")
	if err != nil {
		t.Fatal("company web sign-in after the migration", err)
	}
	if got := liveFamilies(t, f); got != 1 {
		t.Fatalf("live families = %d, want the standard family only", got)
	}
	for _, session := range []app.Result{android, web} {
		if _, err := f.service.Authenticate(t.Context(), session.Token, session.CSRF, false); err != nil {
			t.Fatal("company session after the migration", err)
		}
	}
}
