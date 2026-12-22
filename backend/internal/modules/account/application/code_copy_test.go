package application

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

type copyMail struct {
	purposes map[string]domain.CodePurpose
}

func (m copyMail) SendCode(context.Context, string, string) error { return nil }

func (m copyMail) SendCodeWithPurpose(_ context.Context, address, _ string, purpose domain.CodePurpose, _ string) error {
	m.purposes[address] = purpose
	return nil
}

// A code opens whatever its address can open. When that is an account, the
// mail must not say "create your account" (B-BR-A02).
func TestTheMailNamesTheAccountThatTheCodeOpens(t *testing.T) {
	svc, clock := guessService()
	ctx := context.Background()
	if err := svc.RequestCode(ctx, "ana@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SignUp(ctx, "Ana Silva", "ana@example.invalid", "482916"); err != nil {
		t.Fatal(err)
	}
	sender := copyMail{map[string]domain.CodePurpose{}}
	svc.Mail = sender
	for _, step := range []struct {
		address     string
		asked, want domain.CodePurpose
	}{
		{"ana@example.invalid", "", domain.CodePurposeExisting},
		{"ana@example.invalid", domain.CodePurposeSignup, domain.CodePurposeExisting},
		{"ana@example.invalid", domain.CodePurposeAttach, domain.CodePurposeExisting},
		{"ana@example.invalid", domain.CodePurposeRecovery, domain.CodePurposeRecovery},
		{"new@example.invalid", domain.CodePurposeSignup, domain.CodePurposeSignup},
		{"new@example.invalid", domain.CodePurposeAttach, domain.CodePurposeAttach},
	} {
		clock.advance(61 * time.Second)
		if err := svc.RequestCodeWithPurpose(ctx, step.address, step.asked, "pt-BR"); err != nil {
			t.Fatal(err)
		}
		if got := sender.purposes[step.address]; got != step.want {
			t.Errorf("%s asked %q: the mail says %q, want %q", step.address, step.asked, got, step.want)
		}
	}
	// A client cannot ask for the server's own text.
	delete(sender.purposes, "new@example.invalid")
	clock.advance(61 * time.Second)
	if err := svc.RequestCodeWithPurpose(ctx, "new@example.invalid", domain.CodePurposeExisting, "pt-BR"); err != nil || len(sender.purposes) != 1 {
		t.Errorf("client chose the server text: %v %v", err, sender.purposes)
	}
}
