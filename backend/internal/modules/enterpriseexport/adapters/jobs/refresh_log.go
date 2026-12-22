package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func (r Refresh) logStart(ctx context.Context, current portalgen.Release, inputs candidateRecord, servingKey string, reuses bool) {
	if r.Log != nil {
		r.Log.Info(ctx, "portal.refresh.started", "portal refresh changes the live release",
			slog.String("cause", refreshCause(current, inputs, servingKey)), slog.Bool("reuses_build", reuses))
	}
}

func (r Refresh) logPhase(ctx context.Context, phase string, took time.Duration) {
	if r.Log != nil {
		r.Log.Info(ctx, "portal.refresh.phase", "portal refresh phase finished",
			slog.String("phase", phase), slog.Int64("duration_ms", took.Milliseconds()))
	}
}

// logIgnored records a failure that does not fail the run. A shutdown is none.
func (r Refresh) logIgnored(ctx context.Context, code, msg string, err error) {
	if err != nil && ctx.Err() == nil && r.Log != nil {
		r.Log.Warn(ctx, code, msg, slog.String("error", platformjobs.SafeError(err)))
	}
}

// refreshCause names the most urgent difference to the live release.
func refreshCause(current portalgen.Release, inputs candidateRecord, servingKey string) string {
	live := releaseInputs(current)
	switch {
	case current.ContentSHA256 == "":
		return "no-live-release"
	case live.ExportContentSHA256 != inputs.ExportContentSHA256:
		return "export"
	case live.SourceRevisionID != inputs.SourceRevisionID || live.SourceLeaseID != inputs.SourceLeaseID ||
		live.SourceEdition != inputs.SourceEdition || live.SourceChecksum != inputs.SourceChecksum:
		return "official"
	case current.ServingKey != servingKey:
		return "serving"
	}
	return "design"
}
