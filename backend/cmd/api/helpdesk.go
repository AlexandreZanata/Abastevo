package main

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	helpdeskpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters"
	helpdeskhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters/http"
	helpdeskapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	notificationsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/notifications/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// helpdeskService composes the help reports (B-BR-HELP, ADR-035). Until they
// are switched on, and without private storage, the service is unavailable and
// every route answers 503.
func helpdeskService(cfg config.Config, pool *pgxpool.Pool) *helpdeskapp.Service {
	service := &helpdeskapp.Service{
		Store: helpdeskpg.Store{Pool: pool}, Secret: cfg.CursorSecret, NewID: newUUID,
		Budget: cfg.HelpdeskStorageBudgetBytes, Clock: time.Now,
	}
	if cfg.HelpdeskEnabled && cfg.R2 != nil {
		service.Objects = helpdeskpg.Objects{Config: cfg.R2}
	}
	return service
}

// registerHelpdesk mounts the owner, computer and transfer routes.
func registerHelpdesk(router chi.Router, cfg config.Config, service *helpdeskapp.Service, accounts validateAccess,
	client func(*http.Request) string) {
	// Zero turns off every bound by client address: the recovery when the
	// address cannot be trusted.
	if cfg.PublicReadsPerSecond <= 0 {
		client = nil
	}
	helpdeskhttp.NewHandler(service, sessionOwner(accounts), cfg.CursorSecret, cfg.CanonicalHost, client).RegisterRoutes(router)
}

// registerHelpdeskAdmin mounts the support routes; the router must already
// carry the administration's middleware.
func registerHelpdeskAdmin(router chi.Router, cfg config.Config, pool *pgxpool.Pool, surface *adminhttp.Handler,
	service *helpdeskapp.Service, notifier notificationsapp.Notifier) {
	helpdeskhttp.NewAdmin(surface, helpdeskpg.Store{Pool: pool}, service, helpdeskReplyNotices(notifier), cfg.CursorSecret).
		RegisterRoutes(router)
}

// helpdeskReplyNotices turns an answer of support into the owner's notice
// inside the answering transaction (B-BR-HELP-07).
func helpdeskReplyNotices(notifier notificationsapp.Notifier) func(context.Context, pgx.Tx, helpdeskpg.ReplyNotice) error {
	producers := notificationsapp.Producers{Notifier: notifier, Clock: time.Now}
	return func(ctx context.Context, tx pgx.Tx, n helpdeskpg.ReplyNotice) error {
		return producers.HelpdeskReply(ctx, tx, notificationsapp.HelpdeskReplyFacts{
			AccountID: n.AccountID, ReportID: n.ReportID, MessageID: n.MessageID, Number: n.Number, Subject: n.Subject,
		})
	}
}
