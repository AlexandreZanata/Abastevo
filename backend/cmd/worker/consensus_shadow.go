package main

import (
	"context"
	"log/slog"
	"time"

	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	moderationadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

// consensusShadow wires the consensus-v3 measurement. Off, it adds no
// observer and no query. The returned function logs the last counts.
func consensusShadow(enabled bool, cases *moderationadapters.Store, logger *telemetry.Logger) (func(context.Context, communityapp.ShadowInput), func()) {
	if !enabled {
		return nil, func() {}
	}
	shadow := &communityapp.Shadow{
		Clock:      time.Now,
		Moderation: cases.CaseInReview,
		Log: func(c communityapp.ShadowCounts) {
			logger.Info(context.Background(), "community.consensus_shadow", "consensus shadow counts",
				slog.Int("evaluated", c.Evaluated),
				slog.Int("would_change", c.WouldChange),
				slog.Int("would_dispute", c.WouldDispute),
				slog.Int("would_lower_confidence", c.WouldLowerConfidence),
				slog.Int("failed", c.Failed))
		},
	}
	return shadow.Observe, shadow.Flush
}
