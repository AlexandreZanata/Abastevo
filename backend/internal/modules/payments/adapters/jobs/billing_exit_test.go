package jobs

import (
	"context"
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type exitDrainer struct {
	drained []app.BillingExitChannel
	failure error
}

func (d *exitDrainer) Drain(_ context.Context, channel app.BillingExitChannel) (int, error) {
	d.drained = append(d.drained, channel)
	if channel.Provider == domain.ProviderStripe {
		return 0, d.failure
	}
	return 1, nil
}

func TestBillingExitHandlerDrainsEveryChannel(t *testing.T) {
	drainer := &exitDrainer{failure: errors.New("synthetic store fault")}
	handler := BillingExitHandler{Exits: drainer, Channels: []Channel{
		{Provider: domain.ProviderStripe, Environment: domain.EnvironmentTest, Merchant: "acct_1"},
		{Provider: domain.ProviderAsaas, Environment: domain.EnvironmentTest, Merchant: "merchant_1"},
	}}
	if handler.Kind() != "payment-billing-exit" || handler.Version() != 1 {
		t.Fatalf("handler=%s v%d", handler.Kind(), handler.Version())
	}
	if err := handler.Handle(t.Context(), platform.Job{Payload: []byte(`{"version":1}`)}); !errors.Is(err, drainer.failure) {
		t.Fatalf("err = %v, want the fault of the first channel", err)
	}
	if len(drainer.drained) != 2 || drainer.drained[1].Merchant != "merchant_1" {
		t.Fatalf("drained = %+v, want both channels", drainer.drained)
	}
	for _, raw := range []string{"", `{}`, `{"version":2}`, `{"version":1,"exit":"x"}`} {
		if err := handler.Handle(t.Context(), platform.Job{Payload: []byte(raw)}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("payload %q: err = %v", raw, err)
		}
	}
	if err := (BillingExitHandler{}).Handle(t.Context(), platform.Job{Payload: []byte(`{"version":1}`)}); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("without a service: %v", err)
	}
}
