// Package jobs runs the scheduled work of Abastevo Coins
// (docs/product/community/coins.md).
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// Kinds of the program's jobs.
const (
	SweepKind = "coins-sweep"
	VisitKind = "coins-visit"
)

const (
	// SweepBatch bounds each step of one pass; the next minute continues.
	SweepBatch = 100
	// sweepTime bounds one pass, because the job shares its serial slot with
	// the price validations.
	sweepTime = 30 * time.Second
)

// Sweeper is what one pass runs.
type Sweeper interface {
	Settle(ctx context.Context, batch int) (int, error)
	Release(ctx context.Context, batch int) (app.ReleaseResult, error)
	Forget(ctx context.Context, batch int) (int, error)
}

// Counts is the outcome of one pass, for the log. It names nobody.
type Counts struct {
	Settled, Forgotten int
	app.ReleaseResult
}

// Any reports whether the pass changed something.
func (c Counts) Any() bool { return c != Counts{} }

// Sweep settles, releases and forgets visits. It also runs with the program
// off, so that visits already made still finish (B-BR-COIN-19).
type Sweep struct {
	Service Sweeper
	Report  func(context.Context, Counts)
}

// Kind implements jobs.Handler.
func (Sweep) Kind() string { return SweepKind }

// Version implements jobs.Handler.
func (Sweep) Version() int { return 1 }

// Handle runs the three steps. A failed step does not stop the others; the
// job then fails as a whole and repeating it converges.
func (s Sweep) Handle(ctx context.Context, job platform.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	// Other fields, such as the period of a manual run, change nothing.
	if json.Unmarshal(job.Payload, &payload) != nil || payload.Version != 1 {
		return domain.ErrInvalid
	}
	if s.Service == nil {
		return domain.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, sweepTime)
	defer cancel()
	var counts Counts
	var settle, release, forget error
	counts.Settled, settle = s.Service.Settle(ctx, SweepBatch)
	counts.ReleaseResult, release = s.Service.Release(ctx, SweepBatch)
	counts.Forgotten, forget = s.Service.Forget(ctx, SweepBatch)
	if s.Report != nil && counts.Any() {
		s.Report(ctx, counts)
	}
	return errors.Join(settle, release, forget)
}

// SweepSchedule runs the sweep every minute, whatever the program switch says.
// It skips a minute while a pass still waits or runs: each pass reads the
// current state, so a queue of them would repeat the same work.
func SweepSchedule() platform.Schedule {
	return platform.Schedule{
		Name: "coins-sweep-every-minute", Kind: SweepKind, Version: 1,
		Interval: time.Minute, Enabled: true, Coalesce: true,
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
}

// Visit creates the visit of one validated price whose first attempt failed.
type Visit struct {
	Record func(ctx context.Context, observationID string) error
}

type visitPayload struct {
	Version       int    `json:"version"`
	ObservationID string `json:"observation_id"`
}

// VisitJob is the payload and the dedupe key of a Visit job.
func VisitJob(observationID string) (payload []byte, dedupe string, err error) {
	payload, err = json.Marshal(visitPayload{Version: 1, ObservationID: observationID})
	return payload, "coins-visit:" + observationID, err
}

// Kind implements jobs.Handler.
func (Visit) Kind() string { return VisitKind }

// Version implements jobs.Handler.
func (Visit) Version() int { return 1 }

// Handle records the visit. Repeating it keeps the visit that exists.
func (v Visit) Handle(ctx context.Context, job platform.Job) error {
	var payload visitPayload
	if httpapi.DecodeJSON(job.Payload, &payload) != nil || payload.Version != 1 || !domain.ValidID(payload.ObservationID) {
		return domain.ErrInvalid
	}
	if v.Record == nil {
		return domain.ErrUnavailable
	}
	return v.Record(ctx, payload.ObservationID)
}
