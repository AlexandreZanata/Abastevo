package adapters

import (
	"context"
	"errors"
	"time"

	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const SilenceKind = "org-tracking-silence"

// SilenceHandler discovers only opaque IDs without tenant scope. Every
// operational check is scoped, bounded and retryable on the next tick.
type SilenceHandler struct {
	Pool *pgxpool.Pool
	Now  func() time.Time
}

func (SilenceHandler) Kind() string { return SilenceKind }
func (SilenceHandler) Version() int { return 1 }

func (h SilenceHandler) Handle(ctx context.Context, job jobs.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	if job.Kind != SilenceKind || httpapi.DecodeJSON(job.Payload, &payload) != nil || payload.Version != 1 {
		return app.ErrMalformed
	}
	if h.Pool == nil || ctx == nil {
		return app.ErrUnavailable
	}
	now := time.Now().UTC()
	if h.Now != nil {
		now = h.Now().UTC()
	}
	cursor := "00000000-0000-0000-0000-000000000000"
	var firstError error
	for {
		tenants, err := trackingq.New(h.Pool).SilenceTenants(ctx, cursor)
		if err != nil {
			return storeError(err)
		}
		for _, org := range tenants {
			cursor = org
			tenant, err := kernel.ParseOrgID(org)
			if err != nil {
				return app.ErrUnavailable
			}
			scope, err := kernel.NewOrgScope(tenant)
			if err != nil {
				return app.ErrUnavailable
			}
			for {
				var count int64
				err := database.WithOrgTx(ctx, h.Pool, scope, func(tx pgx.Tx) error {
					var e error
					count, e = trackingq.New(tx).RevalidateSilence(ctx, trackingq.RevalidateSilenceParams{OrgID: org, Observed: timestamp(now)})
					return e
				})
				if err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return err
					}
					firstError = app.ErrUnavailable
					break
				}
				if count < 128 {
					break
				}
			}
		}
		if len(tenants) < 128 {
			return firstError
		}
	}
}
