package jobs

import (
	"context"
	"errors"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// KindBillingExit is the wake-up that tries again to stop a renewal that a person
// or the deletion of an account asked to stop (B-BR-PAY-19).
const KindBillingExit = "payment-billing-exit"

// BillingExitDrainer tries what is due in one account of a provider.
type BillingExitDrainer interface {
	Drain(context.Context, app.BillingExitChannel) (int, error)
}

// BillingExitHandler drains each configured channel. A provider that is not
// configured spends no attempt: its requests wait and the watch of the modules
// tells them.
type BillingExitHandler struct {
	Exits    BillingExitDrainer
	Channels []Channel
}

func (h BillingExitHandler) Kind() string { return KindBillingExit }
func (h BillingExitHandler) Version() int { return 1 }

// Handle fails only when the work itself cannot be read or kept. What a provider
// answers is written in the source of the request, with its own next try.
func (h BillingExitHandler) Handle(ctx context.Context, job platform.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	if httpapi.DecodeJSON(job.Payload, &payload) != nil || payload.Version != 1 {
		return domain.ErrInvalid
	}
	if h.Exits == nil {
		return domain.ErrUnavailable
	}
	var failed error
	for _, channel := range h.Channels {
		_, err := h.Exits.Drain(ctx, app.BillingExitChannel(channel))
		failed = errors.Join(failed, err)
	}
	return failed
}
