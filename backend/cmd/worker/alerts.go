package main

import (
	"context"
	"errors"
	"time"

	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	alertsjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters/jobs"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type capabilityCheck = func(ctx context.Context, tx pgx.Tx, owner, capability string) error

// alertEntitlement is the capability that saving a rule needs in cmd/api. A
// lapsed account is not evaluated; any other refusal is a failure.
func alertEntitlement(check capabilityCheck) func(context.Context, pgx.Tx, string) error {
	return func(ctx context.Context, tx pgx.Tx, owner string) error {
		err := check(ctx, tx, owner, "professional.write")
		if errors.Is(err, subscriptiondomain.ErrDenied) || errors.Is(err, subscriptiondomain.ErrUnauthorized) {
			return alertsadapters.ErrNotEntitled
		}
		return err
	}
}

// registerAlerts adds both handlers, also while the switch is off, so that a
// job queued before it went off still finishes.
func registerAlerts(handlers map[string]jobs.Handler, enabled bool, pool *pgxpool.Pool, paid, entitled func(context.Context, pgx.Tx, string) error, log jobs.Logger) {
	store := alertsadapters.NewStore(pool)
	store.Paid, store.Entitled = paid, entitled
	handlers[alertsjobs.EvaluateKind] = &alertsjobs.Evaluate{Enabled: enabled, Store: store, Now: time.Now, Log: log}
	handlers[alertsjobs.DispatchKind] = alertsjobs.Dispatch{Enabled: enabled, Store: store, Now: time.Now, Log: log}
}

// alertSchedules runs both jobs each minute while the switch is on. Coalesce
// keeps one run of each at a time.
func alertSchedules(enabled bool) []jobs.Schedule {
	build := func(string) map[string]any { return map[string]any{"version": 1} }
	const off = "disabled by configuration"
	// One literal per kind: the test of queued kinds reads them here.
	return []jobs.Schedule{
		{Name: "alerts-evaluate-every-minute", Kind: alertsjobs.EvaluateKind, Version: 1, Interval: time.Minute, Enabled: enabled, Reason: off, Coalesce: true, Build: build},
		{Name: "alerts-dispatch-every-minute", Kind: alertsjobs.DispatchKind, Version: 1, Interval: time.Minute, Enabled: enabled, Reason: off, Coalesce: true, Build: build},
	}
}
