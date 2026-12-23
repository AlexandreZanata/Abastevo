package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	enterprisejobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/adapters/jobs"
	forumapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5/pgxpool"
)

const forumAgendaTimeout = 20 * time.Second

// forumAgenda runs once a minute: it publishes the posts whose date arrived
// (B-BR-FOR-20), then asks for the site when the public feed changed
// (B-BR-FOR-19). Dates stay in their own table: a job that waits for days
// would look like a stuck queue.
type forumAgenda struct {
	publish  func(context.Context) (forumapp.DueReport, error)
	revision func(context.Context) (int64, error)
	// refresh asks for the site and reports false while a build still runs.
	// Nil when this server builds no site.
	refresh func(ctx context.Context, revision int64) (bool, error)
	log     jobs.Logger

	asked int64
}

func (a *forumAgenda) run(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, forumAgendaTimeout)
	defer cancel()
	report, err := a.publish(ctx)
	if err != nil {
		a.log.Warn(ctx, "forum.schedule-unavailable", "due posts will retry in the next minute", slog.String("error", jobs.SafeError(err)))
	}
	if report.Published > 0 {
		a.log.Info(ctx, "forum.schedule-published", "scheduled posts are public", slog.Int("posts", report.Published))
	}
	for id, code := range report.Refused {
		a.log.Warn(ctx, "forum.schedule-refused", "a scheduled post needs a person", slog.String("post_id", id), slog.String("code", code))
	}
	if a.refresh == nil {
		return
	}
	if err := a.refreshSite(ctx); err != nil {
		a.log.Warn(ctx, "forum.site-refresh-unavailable", "the site check will retry in the next minute", slog.String("error", jobs.SafeError(err)))
	}
}

func (a *forumAgenda) refreshSite(ctx context.Context) error {
	revision, err := a.revision(ctx)
	if err != nil || revision == a.asked {
		return err
	}
	asked, err := a.refresh(ctx, revision)
	if err == nil && asked {
		a.asked = revision
	}
	return err
}

// siteRefresh enqueues one export check for each revision of the feed. The
// check builds only when a published editorial post really changed. While a
// build waits or runs, later changes join the next one.
func siteRefresh(pool *pgxpool.Pool) func(context.Context, int64) (bool, error) {
	return func(ctx context.Context, revision int64) (bool, error) {
		for _, kind := range []string{enterprisejobs.ReconcileKind, enterprisejobs.BuildKind, enterprisejobs.RefreshKind} {
			live, err := platform.New(pool).HasLiveJob(ctx, kind)
			if err != nil || live {
				return false, err
			}
		}
		period := fmt.Sprintf("forum-%d", revision)
		payload, err := json.Marshal(map[string]any{"version": 1, "period": period})
		if err != nil {
			return false, err
		}
		_, err = jobs.Enqueue(ctx, pool, enterprisejobs.ReconcileKind, payload, "enterprise-export-reconcile:"+period, 3, time.Time{})
		return err == nil, err
	}
}
