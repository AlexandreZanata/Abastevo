package application

import (
	"context"
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

func TestLoginWithKeyPurposeRefusesUnknownPurposeBeforeAdmission(t *testing.T) {
	svc := testKeyService()
	ctx := context.Background()
	created, err := svc.CreateKeyAccount(ctx, "purposeguard")
	if err != nil {
		t.Fatal(err)
	}
	for _, purpose := range []domain.SessionPurpose{"", "admin", "Company_Web"} {
		if _, err := svc.LoginWithKeyPurpose(ctx, created.Key, purpose); !errors.Is(err, domain.ErrSessionPurposeInvalid) {
			t.Fatalf("purpose %q: got %v, want ErrSessionPurposeInvalid", purpose, err)
		}
	}
	if got := domain.VerdictCode(domain.ErrSessionPurposeInvalid); got != "session-purpose-invalid" {
		t.Fatalf("verdict = %q", got)
	}
	if n, err := svc.Store.CountLiveFamiliesByAccount(ctx, created.Account.ID, svc.Clock.NowUnix()); err != nil || n != 0 {
		t.Fatalf("refused purposes admitted %d families (%v)", n, err)
	}
	company, err := svc.LoginWithKeyPurpose(ctx, created.Key, domain.SessionPurposeCompanyWeb)
	if err != nil {
		t.Fatal(err)
	}
	fam, found, err := svc.Store.Family(ctx, company.Session.FamilyID)
	if err != nil || !found || fam.Purpose != domain.SessionPurposeCompanyWeb {
		t.Fatalf("company web family stored as %q (%v, %v)", fam.Purpose, found, err)
	}
	standard, err := svc.LoginWithKey(ctx, created.Key)
	if err != nil {
		t.Fatal(err)
	}
	if fam, _, _ := svc.Store.Family(ctx, standard.Session.FamilyID); fam.Purpose != domain.SessionPurposeStandard {
		t.Fatalf("standard family stored as %q", fam.Purpose)
	}
}
