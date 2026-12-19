package main

import (
	"context"
	"time"

	officialadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/fcm"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fcmTimeout bounds each token exchange and send.
const fcmTimeout = 10 * time.Second

// weekNoticeSetup wires the new ANP week notice (B-BR-NOTIF-07). Without a
// usable FCM key the handler is nil and the schedule stays disabled.
func weekNoticeSetup(cfg config.Config, pool *pgxpool.Pool, logger *telemetry.Logger) (jobs.Handler, jobs.Schedule) {
	schedule := jobs.Schedule{
		Name: "anp-week-notice", Kind: officialjobs.WeekNotice{}.Kind(), Version: 1,
		Interval: odomain.WeekNoticeInterval, Reason: "push sender not configured",
		Build: func(period string) map[string]any { return map[string]any{"version": 1, "period": period} },
	}
	for _, issue := range cfg.Push.Issues {
		logger.Warn(context.Background(), "push.config_issue", issue)
	}
	if !cfg.Push.Configured() {
		return nil, schedule
	}
	client, err := fcm.NewClient(cfg.Push.FCMServiceAccountJSON, fcmTimeout)
	if err != nil {
		logger.Warn(context.Background(), "push.config_issue", "ANPFUEL_FCM_SERVICE_ACCOUNT_FILE is not a usable service account key with a project_id")
		return nil, schedule
	}
	schedule.Enabled, schedule.Reason = true, ""
	return officialjobs.WeekNotice{Store: officialadapters.WeekNoticeStore{Pool: pool}, Sender: client, Now: time.Now}, schedule
}
