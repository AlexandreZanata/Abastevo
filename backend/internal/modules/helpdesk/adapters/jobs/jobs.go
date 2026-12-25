// Package jobs runs the processing of attachments and the retention of help
// reports (docs/product/helpdesk.md, ADR-035).
package jobs

import (
	"context"
	"encoding/json"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const (
	// processTime bounds one file, so a stuck transfer cannot hold the lane.
	processTime = time.Minute
	// sweepTime bounds one pass, because the job shares its serial slot with
	// other general work.
	sweepTime = 30 * time.Second
)

// retryDelays gives a storage outage time to end before the job dies.
var retryDelays = []time.Duration{time.Minute, 4 * time.Minute, 10 * time.Minute, 30 * time.Minute}

// Processor ends one uploaded file READY or REFUSED.
type Processor interface {
	Process(ctx context.Context, fileID string) error
}

// Process is the handler of one uploaded file.
type Process struct{ Processor Processor }

// Kind implements jobs.Handler.
func (Process) Kind() string { return application.ProcessKind }

// Version implements jobs.Handler.
func (Process) Version() int { return 1 }

// RetryDelay implements jobs.Backoff.
func (Process) RetryDelay(attempts int32) time.Duration {
	return retryDelays[max(0, min(int(attempts), len(retryDelays))-1)]
}

// Handle processes the file the payload names.
func (p Process) Handle(ctx context.Context, job platform.Job) error {
	var payload struct {
		Version int    `json:"version"`
		FileID  string `json:"file_id"`
	}
	if json.Unmarshal(job.Payload, &payload) != nil || payload.Version != 1 {
		return application.ErrInvalid
	}
	if _, ok := application.UUID(payload.FileID); !ok {
		return application.ErrInvalid
	}
	if p.Processor == nil {
		return application.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, processTime)
	defer cancel()
	return p.Processor.Process(ctx, payload.FileID)
}

// Sweeper runs every retention step once.
type Sweeper interface {
	Sweep(ctx context.Context) error
}

// SweepSchedule runs the retention of B-BR-HELP-10.
func SweepSchedule() platform.Schedule {
	return platform.Schedule{
		Name: "helpdesk-sweep-every-five-minutes", Kind: application.SweepKind, Version: 1,
		Interval: 5 * time.Minute, Enabled: true, Coalesce: true,
		Build: func(string) map[string]any { return map[string]any{"version": 1} },
	}
}

// Sweep is the scheduled retention of reports, files, codes and sessions.
type Sweep struct{ Sweeper Sweeper }

// Kind implements jobs.Handler.
func (Sweep) Kind() string { return application.SweepKind }

// Version implements jobs.Handler.
func (Sweep) Version() int { return 1 }

// Handle runs one pass. Repeating it converges.
func (s Sweep) Handle(ctx context.Context, job platform.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(job.Payload, &payload) != nil || payload.Version != 1 {
		return application.ErrInvalid
	}
	if s.Sweeper == nil {
		return application.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, sweepTime)
	defer cancel()
	return s.Sweeper.Sweep(ctx)
}
