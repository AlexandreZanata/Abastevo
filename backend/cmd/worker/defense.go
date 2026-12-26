package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	defensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/advisor"
	defenseapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

// defenseKeeper composes the part of the defence that works on the primary:
// notices, explanations and retention (ADR-036). A wrong list of AI providers
// leaves only the explanations out.
func defenseKeeper(cfg config.Defense, pool *pgxpool.Pool, getenv func(string) (string, bool), log *telemetry.Logger) *defenseapp.Keeper {
	k := &defenseapp.Keeper{Store: defensepg.Store{Pool: pool}, Idle: cfg.Mode == "off", Now: time.Now,
		Log: func(ctx context.Context, level slog.Level, event, message string, attrs ...slog.Attr) {
			args := make([]any, 0, len(attrs))
			for _, a := range attrs {
				args = append(args, a)
			}
			if level >= slog.LevelError {
				log.Error(ctx, event, message, args...)
				return
			}
			log.Warn(ctx, event, message, args...)
		}}
	if cfg.Problem != "" {
		log.Error(context.Background(), "defense.configuration", "the defence stays off", slog.String("error", cfg.Problem))
	}
	if k.Idle {
		return k
	}
	if cfg.Webhook != "" {
		k.Notifier = defenseNotifier{alerts.WebhookNotifier{URL: cfg.Webhook}}
	} else {
		log.Warn(context.Background(), "defense.no_route", "incidents are recorded without notices")
	}
	providers, err := advisor.ParseProviders(cfg.AIProviders, getenv)
	if err != nil {
		// The error names the variable at fault and never a value.
		log.Error(context.Background(), "defense.ai_configuration", "incidents get no explanation", slog.String("error", err.Error()))
	}
	for _, p := range providers {
		k.Advisors = append(k.Advisors, advisor.NewClient(p))
	}
	return k
}

// defenseNotifier uses the alert route of the monitoring.
type defenseNotifier struct{ route alerts.Notifier }

func (n defenseNotifier) Notify(ctx context.Context, notice defenseapp.Notice) error {
	severity := alerts.SeverityWarning
	if notice.Urgent {
		severity = alerts.SeverityCritical
	}
	return n.route.Notify(ctx, alerts.Alert{Name: notice.Code, Severity: severity, State: alerts.StateFiring, Detail: notice.Text, FiredAt: time.Now().UTC().Format(time.RFC3339)})
}
