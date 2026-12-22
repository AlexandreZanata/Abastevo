package jobs

import (
	"context"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// KindPaymentSettlement is the durable job kind enqueued with a settlement.
const KindPaymentSettlement = "payment-settlement"

// Settled completes the job that every settlement queues. The settlement, its
// grant and the paid order commit in the same transaction as the job, so
// nothing is left to do: the job is the place for a later effect, such as a
// receipt. Without a handler the first web payment became a dead job.
type Settled struct{}

func (Settled) Kind() string { return KindPaymentSettlement }

func (Settled) Version() int { return 1 }

func (Settled) Handle(context.Context, platform.Job) error { return nil }
