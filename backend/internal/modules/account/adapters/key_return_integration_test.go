//go:build integration

package adapters

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

func TestKeyOnlyReturnAfterFamilyCleanup(t *testing.T) {
	svc, clock, _ := freshService(t)
	ctx := t.Context()
	created, err := svc.CreateKeyAccount(ctx, "returnprobe")
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.LoginWithKey(ctx, created.Key)
	if err != nil {
		t.Fatal(err)
	}
	old := first.Session
	if _, err := svc.ValidateAccess(ctx, old.FamilyID, "bad"); !errors.Is(err, domain.ErrCodeUnknown) {
		t.Fatalf("wrong proof for live family: %v", err)
	}
	age := int64(domain.RefreshAbsoluteLifetimeDays)*86400 + int64(domain.SessionPurgeGraceSeconds)
	clock.advance(time.Duration(age+1) * time.Second)
	if _, err := svc.Refresh(ctx, old.FamilyID, old.RefreshToken); !errors.Is(err, domain.ErrSessionExpired) {
		t.Fatalf("before cleanup: %v", err)
	}
	if n, err := svc.Store.PurgeExpiredFamilies(ctx, clock.NowUnix()-age); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if id, err := svc.ValidateAccess(ctx, old.FamilyID, old.AccessToken); id != "" || !errors.Is(err, domain.ErrSessionExpired) {
				t.Errorf("access after cleanup: %v", err)
			}
			if s, err := svc.Refresh(ctx, old.FamilyID, old.RefreshToken); s.AccessToken != "" || s.RefreshToken != "" || !errors.Is(err, domain.ErrSessionExpired) {
				t.Errorf("refresh after cleanup: %v", err)
			}
		}()
	}
	wg.Wait()
	again, err := svc.LoginWithKey(ctx, created.Key)
	if err != nil || again.Account.ID != created.Account.ID || again.Session.FamilyID == old.FamilyID {
		t.Fatalf("return with saved key: %v", err)
	}
	if id, err := svc.ValidateAccess(ctx, again.Session.FamilyID, again.Session.AccessToken); err != nil || id != created.Account.ID {
		t.Fatalf("new proof: %v", err)
	}
}
