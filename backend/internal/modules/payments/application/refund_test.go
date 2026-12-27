package application_test

import (
	"context"
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
)

// unreached fails the test when an incomplete request goes past its checks.
type unreached struct {
	app.RefundStore
	t *testing.T
}

func (u unreached) VerifyOperator(context.Context, string, string, string) error {
	u.t.Error("an incomplete refund request reached the operator check")
	return errors.New("synthetic refusal")
}

func TestRefundRequestIsCompleteBeforeTheOperatorCheck(t *testing.T) {
	complete := app.RefundRequest{
		Provider: domain.ProviderAsaas, Environment: domain.EnvironmentTest, Merchant: "synthetic-merchant",
		RemotePaymentID: "pay_synthetic", Reason: "synthetic reason", ActorID: "op_1", Proof: "proof", OperationKey: "op_key",
	}
	for name, remove := range map[string]func(*app.RefundRequest){
		"merchant":  func(r *app.RefundRequest) { r.Merchant = "" },
		"payment":   func(r *app.RefundRequest) { r.RemotePaymentID = "" },
		"operation": func(r *app.RefundRequest) { r.OperationKey = "" },
		"reason":    func(r *app.RefundRequest) { r.Reason = "" },
		"actor":     func(r *app.RefundRequest) { r.ActorID = "" },
		"proof":     func(r *app.RefundRequest) { r.Proof = "" },
	} {
		t.Run(name, func(t *testing.T) {
			request, guard := complete, unreached{t: t}
			remove(&request)
			if _, err := (&app.RefundService{Store: guard, Proof: guard}).Request(t.Context(), request); !errors.Is(err, domain.ErrInvalid) {
				t.Fatal("incomplete request", err)
			}
		})
	}
}
