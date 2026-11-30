//go:build integration

package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// Real-SQL session budget with company_web families: they count only while
// their access token is unexpired, and the standard rule is unchanged.

func TestCompanyWebFamiliesCountOnlyWhileAccessIsLiveOnRealSQL(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := context.Background()
	created, err := svc.CreateKeyAccount(ctx, "companybudgetsql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < domain.MaxLiveSessionsPerAccount; i++ {
		if _, err := svc.LoginWithKey(ctx, created.Key); err != nil {
			t.Fatalf("standard login %d: %v", i, err)
		}
	}
	company, err := svc.LoginWithKeyPurpose(ctx, created.Key, domain.SessionPurposeCompanyWeb)
	if err != nil {
		t.Fatal(err)
	}
	store := svc.Store.(*PGStore)
	var purpose string
	if err := store.pool.QueryRow(ctx, "SELECT purpose FROM account_session_families WHERE id=$1", company.Session.FamilyID).Scan(&purpose); err != nil || purpose != "company_web" {
		t.Fatalf("company web family stored as %q (%v)", purpose, err)
	}
	for _, purpose := range []domain.SessionPurpose{domain.SessionPurposeStandard, domain.SessionPurposeCompanyWeb} {
		if _, err := svc.LoginWithKeyPurpose(ctx, created.Key, purpose); !errors.Is(err, domain.ErrSessionBudgetExhausted) {
			t.Fatalf("%s login with an unexpired company web family must be over budget, got %v", purpose, err)
		}
	}
	// Access expiry frees the company web slot; expired standard access
	// tokens keep counting until revocation or absolute expiry.
	clock.advance(time.Duration(domain.SessionAccessTTLSeconds) * time.Second)
	if n, err := svc.Store.CountLiveFamiliesByAccount(ctx, company.Account.ID, clock.NowUnix()); err != nil || n != domain.MaxLiveSessionsPerAccount-1 {
		t.Fatalf("live families after company web access expiry = %d (%v), want %d", n, err, domain.MaxLiveSessionsPerAccount-1)
	}
	if _, err := svc.LoginWithKey(ctx, created.Key); err != nil {
		t.Fatalf("standard login after company web access expiry: %v", err)
	}
	if _, err := svc.LoginWithKey(ctx, created.Key); !errors.Is(err, domain.ErrSessionBudgetExhausted) {
		t.Fatalf("eleventh standard live family must be refused, got %v", err)
	}
}

func TestCompanyWebFamilyNeverRefreshesOnRealSQL(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := context.Background()
	created, err := svc.CreateKeyAccount(ctx, "companyrefreshsql")
	if err != nil {
		t.Fatal(err)
	}
	company, err := svc.LoginWithKeyPurpose(ctx, created.Key, domain.SessionPurposeCompanyWeb)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{company.Session.RefreshToken, "tok-not-a-real-token"} {
		if _, err := svc.Refresh(ctx, company.Session.FamilyID, token); !errors.Is(err, domain.ErrSessionInvalid) {
			t.Fatalf("company web refresh must refuse like an invalid token, got %v", err)
		}
	}
	// The store refuses a direct rotation too, without changing the family.
	store := svc.Store.(*PGStore)
	before, _, err := store.Family(ctx, company.Session.FamilyID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Rotate(ctx, company.Session.FamilyID, before.RefreshHash, "salt", "hash", "salt", "hash", clock.NowUnix()+60, clock.NowUnix()); !errors.Is(err, domain.ErrSessionInvalid) {
		t.Fatalf("store rotated a company web family: %v", err)
	}
	after, _, err := store.Family(ctx, company.Session.FamilyID)
	if err != nil {
		t.Fatal(err)
	}
	if after != before || after.RevokedAt != 0 || after.Purpose != domain.SessionPurposeCompanyWeb {
		t.Fatalf("refused refresh changed the company web family")
	}
	if _, err := svc.ValidateAccess(ctx, company.Session.FamilyID, company.Session.AccessToken); err != nil {
		t.Fatalf("unconsumed company web access must still prove the account: %v", err)
	}
	standard, err := svc.LoginWithKey(ctx, created.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, standard.Session.FamilyID, standard.Session.RefreshToken); err != nil {
		t.Fatalf("standard refresh: %v", err)
	}
}
