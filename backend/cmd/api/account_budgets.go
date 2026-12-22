package main

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/metrics"
)

// accountBudgetSignal counts and logs every refusal by an account budget that
// the whole country shares. The person only reads "try later", or the usual
// 202 for a mailed code, so this is the only trace that sign-up is closed.
func accountBudgetSignal(reg *metrics.Registry, logger *telemetry.Logger) (func(context.Context, string), error) {
	refusals, err := reg.Counter("account_budget_refusals_total", "Requests refused by an account budget that the whole country shares.", "budget")
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, budget string) {
		_ = refusals.Inc(reg, map[string]string{"budget": budget})
		logger.Warn(ctx, "account.budget_refused", "national account budget exhausted", "budget", budget)
	}, nil
}
